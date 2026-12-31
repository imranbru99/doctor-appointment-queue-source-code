package app

import (
	"encoding/csv"
	"fmt"
	"slices"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

var methods = []string{"cash", "bkash", "nagad", "card"}

// pay takes the fee for one serial. The table allows one fee per serial, so a double click cannot take it twice.
func (s *service) pay(ws, uid int64, b Row, kind, reason, method string, discount int64) (int64, error) {
	if !slices.Contains(kinds, kind) || !slices.Contains(methods, method) {
		return 0, no("Choose the kind of visit and how it is paid.")
	}
	id := int64(0)
	err := s.a.DB.Tx(func(t *tx) error {
		sit, err := t.One("SELECT * FROM sittings WHERE id=? AND workspace_id=?", b.I("sitting_id"), ws)
		if err != nil || sit == nil {
			return err
		}
		doc, err := t.One("SELECT * FROM doctors WHERE id=?", b.I("doctor_id"))
		if err != nil {
			return err
		}
		if t.Int("SELECT COUNT(*) FROM bookings WHERE id=? AND workspace_id=? AND status NOT IN('cancelled','no_show')", b.I("id"), ws) == 0 {
			return no("This serial is cancelled or the patient did not come.")
		}
		fee := feeOf(doc, kind, lastVisit(t, b.I("patient_id"), b.I("doctor_id"), sit.S("day")), sit.S("day"))
		if discount < 0 || discount > fee {
			return no("The discount cannot be larger than the fee.")
		}
		if discount > 0 && strings.TrimSpace(reason) == "" {
			return no("Write the reason for the discount.")
		}
		if discount == 0 {
			reason = ""
		}
		if t.Int("SELECT COUNT(*) FROM payments WHERE booking_id=? AND type='fee'", b.I("id")) > 0 {
			return no("The fee of this serial is paid already.")
		}
		nr, err := receiptNo(t, ws)
		if err != nil {
			return err
		}
		if _, err = t.Run("UPDATE bookings SET kind=? WHERE id=?", kind, b.I("id")); err != nil {
			return err
		}
		id, err = t.Insert("payments", Row{"workspace_id": ws, "booking_id": b.I("id"), "doctor_id": b.I("doctor_id"), "receipt_no": nr, "type": "fee", "kind": kind, "fee": fee, "discount": discount, "reason": platform.Trunc(160, reason), "amount": fee - discount, "method": method, "taken_by": uid, "day": today(), "created_at": platform.Now()})
		return err
	})
	return id, err
}

func receiptNo(t *tx, ws int64) (int64, error) {
	r, err := t.One("UPDATE clinics SET last_receipt=last_receipt+1 WHERE workspace_id=? RETURNING last_receipt", ws)
	return r.I("last_receipt"), err
}

// refund gives the whole amount of a receipt back, once.
func (s *service) refund(ws, uid, payment int64, reason string) (int64, error) {
	if strings.TrimSpace(reason) == "" {
		return 0, no("Write the reason for the refund.")
	}
	id := int64(0)
	err := s.a.DB.Tx(func(t *tx) error {
		p, err := t.One("SELECT * FROM payments WHERE id=? AND workspace_id=? AND type='fee'", payment, ws)
		if err != nil {
			return err
		}
		if p == nil {
			return platform.ErrNotFound
		}
		if t.Int("SELECT COUNT(*) FROM payments WHERE booking_id=? AND type='refund'", p.I("booking_id")) > 0 {
			return no("This fee was given back already.")
		}
		nr, err := receiptNo(t, ws)
		if err != nil {
			return err
		}
		id, err = t.Insert("payments", Row{"workspace_id": ws, "booking_id": p.I("booking_id"), "doctor_id": p.I("doctor_id"), "receipt_no": nr, "type": "refund", "kind": p.S("kind"), "fee": -p.I("fee"), "discount": -p.I("discount"), "reason": platform.Trunc(160, reason), "amount": -p.I("amount"), "method": p.S("method"), "taken_by": uid, "day": today(), "created_at": platform.Now()})
		return err
	})
	return id, err
}

// closeCash counts everything since the last closing and marks it as closed.
func (s *service) closeCash(ws, uid, counted int64, note string) (int64, error) {
	id := int64(0)
	err := s.a.DB.Tx(func(t *tx) error {
		r, err := t.One("SELECT COUNT(*) AS n,COALESCE(SUM(amount),0) AS total,COALESCE(SUM(CASE WHEN method='cash' THEN amount END),0) AS cash FROM payments WHERE workspace_id=? AND closing_id=0", ws)
		if err != nil {
			return err
		}
		if r.I("n") == 0 {
			return no("There is nothing to close.")
		}
		if counted != r.I("cash") && strings.TrimSpace(note) == "" {
			return no("The counted cash differs. Write a note that explains it.")
		}
		if id, err = t.Insert("closings", Row{"workspace_id": ws, "day": today(), "receipts": r.I("n"), "total": r.I("total"), "cash": r.I("cash"), "other": r.I("total") - r.I("cash"), "counted": counted, "note": platform.Trunc(300, note), "closed_by": uid, "created_at": platform.Now()}); err != nil {
			return err
		}
		_, err = t.Run("UPDATE payments SET closing_id=? WHERE workspace_id=? AND closing_id=0", id, ws)
		return err
	})
	return id, err
}

const incomeSQL = `SELECT d.id,d.name,d.name_bn,SUM(y.type='fee') AS receipts,
SUM(CASE WHEN y.kind='new' AND y.type='fee' THEN 1 ELSE 0 END) AS new,SUM(CASE WHEN y.kind='follow' AND y.type='fee' THEN 1 ELSE 0 END) AS follow,SUM(CASE WHEN y.kind='report' AND y.type='fee' THEN 1 ELSE 0 END) AS report,
SUM(CASE WHEN y.type='fee' THEN y.fee ELSE 0 END) AS fees,SUM(CASE WHEN y.type='fee' THEN y.discount ELSE 0 END) AS discounts,-SUM(CASE WHEN y.type='refund' THEN y.amount ELSE 0 END) AS refunds,SUM(y.amount) AS total,
SUM(CASE WHEN y.method='cash' THEN y.amount ELSE 0 END) AS cash,SUM(CASE WHEN y.method<>'cash' THEN y.amount ELSE 0 END) AS other
FROM payments y JOIN doctors d ON d.id=y.doctor_id WHERE y.workspace_id=? AND y.day BETWEEN ? AND ? AND `

// income adds up the money by doctor. Accounts see it for everybody, a doctor only their own.
func (s *service) income(e eye, from, to string) ([]Row, Row, error) {
	cond := e.only("y.doctor_id")
	if e.Role == "viewer" {
		cond = "1=1"
	}
	rs, err := s.a.DB.All(incomeSQL+cond+" GROUP BY d.id ORDER BY total DESC,d.id", e.WS, from, to)
	return rs, total(rs, "receipts", "new", "follow", "report", "fees", "discounts", "refunds", "total", "cash", "other"), err
}

func total(rs []Row, keys ...string) Row {
	t := Row{}
	for _, k := range keys {
		n := int64(0)
		for _, r := range rs {
			n += r.I(k)
		}
		t[k] = n
	}
	return t
}

// work reports each session: patients, waiting time, length of a visit and people who did not come.
func (s *service) work(e eye, from, to string) ([]Row, Row, error) {
	rs, err := s.a.DB.All(`SELECT s.id,s.day,s.start_min,s.max_patients,d.name AS doctor,d.name_bn AS doctor_bn,h.name AS chamber,h.name_bn AS chamber_bn,s.status,
COUNT(CASE WHEN b.status<>'cancelled' THEN 1 END) AS booked,COUNT(CASE WHEN b.status='done' THEN 1 END) AS seen,COUNT(CASE WHEN b.status='no_show' THEN 1 END) AS missed,COUNT(CASE WHEN b.status='cancelled' THEN 1 END) AS cancelled,COUNT(CASE WHEN b.source='online' AND b.status<>'cancelled' THEN 1 END) AS online,
COALESCE(SUM(CASE WHEN b.status='done' AND b.called_at>0 AND b.arrived_at>0 THEN MAX(b.called_at-MAX(b.arrived_at,MIN(s.starts_at,s.started_at)),0) END),0) AS wait_sum,COUNT(CASE WHEN b.status='done' AND b.called_at>0 AND b.arrived_at>0 THEN 1 END) AS wait_n,
COALESCE(SUM(CASE WHEN b.status='done' AND b.called_at>0 THEN b.out_at-b.called_at END),0) AS visit_sum,COUNT(CASE WHEN b.status='done' AND b.called_at>0 THEN 1 END) AS visit_n
FROM sittings s JOIN doctors d ON d.id=s.doctor_id JOIN chambers h ON h.id=s.chamber_id LEFT JOIN bookings b ON b.sitting_id=s.id
WHERE s.workspace_id=? AND s.day BETWEEN ? AND ? AND s.starts_at<? AND `+e.only("s.doctor_id")+` GROUP BY s.id ORDER BY s.day DESC,s.start_min DESC,s.id`, e.WS, from, to, platform.Now())
	t := total(rs, "booked", "seen", "missed", "cancelled", "online", "wait_sum", "wait_n", "visit_sum", "visit_n")
	for _, r := range append(rs, t) {
		r["wait"], r["visit"] = r.I("wait_sum")/max(r.I("wait_n"), 1), r.I("visit_sum")/max(r.I("visit_n"), 1)
	}
	return rs, t, err
}

func span(c *ctx) (string, string) {
	from, to := c.F("from"), c.F("to")
	if !validDay(from) || !validDay(to) || to < from || addDays(from, 400) < to {
		return addDays(today(), -29), today()
	}
	return from, to
}

func (s *service) moneyBoard(c *ctx) (Row, error) {
	e := s.eye(c)
	now, all, err := s.income(e, today(), today())
	if err != nil {
		return nil, err
	}
	_, month, err := s.income(e, today()[:8]+"01", today())
	if err != nil {
		return nil, err
	}
	cl, err := s.closings(e.WS, 8)
	return Row{"Title": "Money today", "Accounts": true, "Rows": now, "All": all, "Month": month, "Closings": cl, "Open": s.a.DB.Int("SELECT COALESCE(SUM(amount),0) FROM payments WHERE workspace_id=? AND closing_id=0", e.WS)}, err
}

func (s *service) closings(ws int64, n int) ([]Row, error) {
	return s.a.DB.All("SELECT z.*,z.counted-z.cash AS diff,u.name FROM closings z LEFT JOIN users u ON u.id=z.closed_by WHERE z.workspace_id=? ORDER BY z.id DESC LIMIT ?", ws, n)
}

func sheet(c *ctx, name string, head []string, rows [][]string) error {
	c.W.Header().Set("Content-Type", "text/csv; charset=utf-8")
	c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	_, _ = c.W.Write([]byte("\ufeff")) // spreadsheet programs need it to read Bangla
	w := csv.NewWriter(c.W)
	_ = w.Write(head)
	for _, r := range rows {
		for i := range r {
			r[i] = platform.CSVSafe(r[i])
		}
		_ = w.Write(r)
	}
	w.Flush()
	return w.Error()
}

func (s *service) moneyRoutes() {
	a := s.a
	a.Member("POST /app/bookings/{id}/fee", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		b, err := s.booking(e, c.ID("id"))
		if err != nil {
			return err
		}
		off, ok := money(c.F("discount"))
		if !ok {
			return bad(c, "Enter the discount as an amount in taka.")
		}
		id, err := s.pay(e.WS, e.UID, b, c.F("kind"), c.F("reason"), c.F("method"), off)
		if err != nil {
			return speak(c, err)
		}
		s.poke(e.WS, b.I("sitting_id"))
		if c.F("print") == "1" {
			return c.Go(fmt.Sprintf("/app/receipts/%d", id), "")
		}
		return c.Go(s.back(c, b.I("sitting_id")), say(c.Lang, "Fee taken for serial %s.", b.I("serial")))
	}))
	a.Member("GET /app/receipts/{id}", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		p, err := a.DB.One("SELECT y.*,b.serial,b.sitting_id,p.name,p.phone,u.name AS taker,s.day AS visit_day,d.name AS doctor,d.name_bn AS doctor_bn,d.degrees,d.degrees_bn,(SELECT id FROM payments z WHERE z.booking_id=y.booking_id AND z.type='refund') AS refund_id FROM payments y JOIN bookings b ON b.id=y.booking_id JOIN patients p ON p.id=b.patient_id JOIN sittings s ON s.id=b.sitting_id JOIN doctors d ON d.id=y.doctor_id LEFT JOIN users u ON u.id=y.taken_by WHERE y.id=? AND y.workspace_id=?", c.ID("id"), e.WS)
		if err != nil {
			return err
		}
		if p == nil || !e.desk(p.I("doctor_id")) {
			return platform.ErrNotFound
		}
		cl, err := s.clinic(e.WS)
		if err != nil {
			return err
		}
		return c.Render("receipt", Row{"Title": "Receipt", "P": p, "Clinic": cl, "Refund": e.Role != "manager" && p.S("type") == "fee" && p.I("refund_id") == 0})
	}))
	a.Member("POST /app/receipts/{id}/refund", "editor", roles(counter, func(c *ctx) error {
		id, err := s.refund(c.WSID(), c.UID(), c.ID("id"), c.F("reason"))
		if err != nil {
			return speak(c, err)
		}
		c.Audit("fee.refund", c.R.PathValue("id"))
		s.poke(c.WSID(), 0)
		return c.Go(fmt.Sprintf("/app/receipts/%d", id), "The fee was given back.")
	}))
	a.Member("GET /app/cash", "editor", roles(counter, func(c *ctx) error {
		ws := c.WSID()
		rs, err := a.DB.All("SELECT y.*,b.serial,p.name,u.name AS taker,d.name AS doctor,d.name_bn AS doctor_bn FROM payments y JOIN bookings b ON b.id=y.booking_id JOIN patients p ON p.id=b.patient_id JOIN doctors d ON d.id=y.doctor_id LEFT JOIN users u ON u.id=y.taken_by WHERE y.workspace_id=? AND y.closing_id=0 ORDER BY y.id DESC LIMIT 500", ws)
		if err != nil {
			return err
		}
		sum, err := a.DB.All("SELECT method,SUM(amount) AS n,COUNT(*) AS c FROM payments WHERE workspace_id=? AND closing_id=0 GROUP BY method ORDER BY method='cash' DESC,method", ws)
		if err != nil {
			return err
		}
		cl, err := s.closings(ws, 20)
		if err != nil {
			return err
		}
		hand := int64(0)
		for _, m := range sum {
			if m.S("method") == "cash" {
				hand = m.I("n")
			}
		}
		return c.Render("cash", Row{"Title": "Cash", "Rows": rs, "Methods": sum, "Cash": hand, "Total": total(sum, "n").I("n"), "Closings": cl})
	}))
	a.Member("POST /app/cash/close", "editor", roles(counter, func(c *ctx) error {
		n, ok := money(c.F("counted"))
		if !ok || c.F("counted") == "" {
			return bad(c, "Enter the counted cash as an amount in taka.")
		}
		id, err := s.closeCash(c.WSID(), c.UID(), n, c.F("note"))
		if err != nil {
			return speak(c, err)
		}
		c.Audit("cash.close", fmt.Sprint(id))
		s.poke(c.WSID(), 0)
		return c.Go("/app/cash", "The day is closed.")
	}))
	a.Member("GET /app/reports", "viewer", func(c *ctx) error {
		e := s.eye(c)
		from, to := span(c)
		d := Row{"Title": "Reports", "From": from, "To": to, "Today": today(), "Week": addDays(today(), -6), "Month": today()[:8] + "01"}
		if e.Role != "editor" {
			rs, t, err := s.income(e, from, to)
			if err != nil {
				return err
			}
			top := int64(1)
			for _, r := range rs {
				top = max(top, r.I("total"))
			}
			d["Income"], d["IncomeSum"], d["Top"] = rs, t, top
		}
		if e.Role != "viewer" {
			rs, t, err := s.work(e, from, to)
			if err != nil {
				return err
			}
			d["Work"], d["WorkSum"] = rs, t
			days, by := []platform.Point{}, map[string]int64{}
			for _, r := range rs {
				by[r.S("day")] += r.I("seen")
			}
			for i := 0; i < 31 && addDays(from, i) <= to; i++ {
				x := addDays(from, i)
				days = append(days, platform.Point{Label: digits(c.Lang, x[8:]), N: by[x]})
			}
			d["Chart"] = days
		}
		return c.Render("reports", d)
	})
	a.Member("GET /app/reports/income.csv", "viewer", roles("owner,manager,viewer", func(c *ctx) error {
		from, to := span(c)
		rs, _, err := s.income(s.eye(c), from, to)
		if err != nil {
			return err
		}
		out := [][]string{}
		for _, r := range rs {
			rec := []string{r.S("name")}
			for _, k := range []string{"receipts", "new", "follow", "report"} {
				rec = append(rec, r.S(k))
			}
			for _, k := range []string{"fees", "discounts", "refunds", "total", "cash", "other"} {
				rec = append(rec, amount(r.I(k)))
			}
			out = append(out, rec)
		}
		return sheet(c, "income-"+from+"-"+to, []string{"doctor", "receipts", "new", "follow_up", "report", "fees", "discounts", "refunds", "total", "cash", "other"}, out)
	}))
	a.Member("GET /app/reports/sessions.csv", "editor", roles(desk, func(c *ctx) error {
		from, to := span(c)
		rs, _, err := s.work(s.eye(c), from, to)
		if err != nil {
			return err
		}
		out := [][]string{}
		for _, r := range rs {
			out = append(out, []string{r.S("day"), clock("en", r.I("start_min")), r.S("doctor"), r.S("chamber"), r.S("status"), r.S("booked"), r.S("online"), r.S("seen"), r.S("missed"), r.S("cancelled"), minutes(r.I("wait")), minutes(r.I("visit"))})
		}
		return sheet(c, "sessions-"+from+"-"+to, []string{"day", "start", "doctor", "chamber", "status", "booked", "online", "seen", "no_show", "cancelled", "average_wait_minutes", "average_visit_minutes"}, out)
	}))
	a.Member("GET /app/reports/closings.csv", "viewer", roles("owner,editor,viewer", func(c *ctx) error {
		rs, err := s.closings(c.WSID(), 5000)
		if err != nil {
			return err
		}
		out := [][]string{}
		for _, r := range rs {
			out = append(out, []string{r.S("day"), r.S("receipts"), amount(r.I("total")), amount(r.I("cash")), amount(r.I("other")), amount(r.I("counted")), amount(r.I("diff")), r.S("note"), r.S("name")})
		}
		return sheet(c, "closings", []string{"day", "receipts", "total", "cash", "other", "counted", "difference", "note", "closed_by"}, out)
	}))
}

func amount(n int64) string    { return fmt.Sprintf("%.2f", float64(n)/100) }
func minutes(sec int64) string { return fmt.Sprintf("%.1f", float64(sec)/60) }
