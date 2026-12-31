package app

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

const countCols = `,(SELECT COUNT(*) FROM bookings b WHERE b.sitting_id=s.id AND b.status<>'cancelled') AS taken
,(SELECT COUNT(*) FROM bookings b WHERE b.sitting_id=s.id AND b.status='arrived') AS waiting
,(SELECT COUNT(*) FROM bookings b WHERE b.sitting_id=s.id AND b.status='done') AS seen
,(SELECT COUNT(*) FROM bookings b WHERE b.sitting_id=s.id AND b.status='booked') AS coming
,(SELECT COUNT(*) FROM bookings b WHERE b.sitting_id=s.id AND b.status='no_show') AS missed
,(SELECT serial FROM bookings b WHERE b.sitting_id=s.id AND b.status IN('called','in_room') ORDER BY b.status='called' DESC LIMIT 1) AS now_serial`

// sittings lists sessions with their counters.
func (s *service) sittings(ws int64, cond string, args ...any) ([]Row, error) {
	return s.a.DB.All("SELECT "+sittingCols+countCols+sittingFrom+"WHERE s.workspace_id=? AND "+cond, append([]any{ws}, args...)...)
}

func (s *service) dashboard(c *ctx) (string, Row, error) {
	e, day := s.eye(c), today()
	if e.Role == "viewer" {
		d, err := s.moneyBoard(c)
		return "dash", d, err
	}
	rs, err := s.sittings(e.WS, "s.day=? AND "+e.only("s.doctor_id")+" ORDER BY s.status IN('ended','cancelled'),s.start_min,s.id", day)
	if err != nil {
		return "", nil, err
	}
	next, err := s.sittings(e.WS, "s.day>? AND s.status='planned' AND "+e.only("s.doctor_id")+" ORDER BY s.day,s.start_min LIMIT 6", day)
	if err != nil {
		return "", nil, err
	}
	sum := Row{}
	for _, k := range []string{"taken", "waiting", "seen", "coming", "missed"} {
		n := int64(0)
		for _, r := range rs {
			n += r.I(k)
		}
		sum[k] = n
	}
	for _, r := range rs {
		q, pace, err := outlook(s.a.DB, r)
		if err != nil {
			return "", nil, err
		}
		r["pace"] = int64(pace + 0.5)
		line := []Row{}
		for _, b := range q {
			if len(line) < 5 && b.S("status") == "arrived" {
				line = append(line, b)
			}
		}
		r["line"] = line
	}
	out := Row{"Title": "Today", "Day": day, "Rows": rs, "Next": next, "Sum": sum, "Eye": e}
	out["Messages"] = s.a.DB.Int("SELECT COUNT(*) FROM messages WHERE workspace_id=? AND status='ready' AND created_at>? AND "+e.only("doctor_id"), e.WS, platform.Now()-2*86400)
	if e.Role != "manager" {
		out["Open"] = s.a.DB.Int("SELECT COALESCE(SUM(amount),0) FROM payments WHERE workspace_id=? AND closing_id=0", e.WS)
	}
	out["Start"] = e.Role == "owner" && s.a.DB.Int("SELECT COUNT(*) FROM schedules WHERE workspace_id=?", e.WS) == 0
	out["Chambers"] = s.a.DB.Int("SELECT COUNT(*) FROM chambers WHERE workspace_id=?", e.WS)
	out["DoctorCount"] = s.a.DB.Int("SELECT COUNT(*) FROM doctors WHERE workspace_id=?", e.WS)
	return "dash", out, nil
}

func (s *service) deskRoutes() {
	a := s.a
	a.Member("GET /app/sittings", "editor", roles(desk, func(c *ctx) error {
		e, from := s.eye(c), c.F("from")
		if !validDay(from) {
			from = today()
		}
		rs, err := s.sittings(e.WS, "s.day BETWEEN ? AND ? AND "+e.only("s.doctor_id")+" ORDER BY s.day,s.start_min,s.id", from, addDays(from, 6))
		if err != nil {
			return err
		}
		days := []Row{}
		for i := range 7 {
			d, list := addDays(from, i), []Row{}
			for _, r := range rs {
				if r.S("day") == d {
					list = append(list, r)
				}
			}
			days = append(days, Row{"Day": d, "Rows": list, "Today": d == today()})
		}
		docs, err := a.DB.All("SELECT id,name,name_bn FROM doctors d WHERE workspace_id=? AND active=1 AND "+e.only("d.id")+" ORDER BY name", e.WS)
		if err != nil {
			return err
		}
		chambers, err := a.DB.All("SELECT id,name,name_bn FROM chambers WHERE workspace_id=? ORDER BY name", e.WS)
		if err != nil {
			return err
		}
		return c.Render("sittings", Row{"Title": "Sessions", "Days": days, "From": from, "Prev": addDays(from, -7), "Next": addDays(from, 7), "Doctors": docs, "Chambers": chambers, "Today": today()})
	}))
	a.Member("POST /app/sittings", "editor", roles(desk, func(c *ctx) error {
		e, day, doc, ch := s.eye(c), c.F("day"), atoi(c.F("doctor")), atoi(c.F("chamber"))
		from, ok1 := parseMinute(c.F("from"))
		to, ok2 := parseMinute(c.F("to"))
		most, each := atoi(c.F("max")), atoi(c.F("minutes"))
		if !ok1 || !ok2 || to <= from || !validDay(day) || unixAt(day, to) < platform.Now() || day > addDays(today(), 120) {
			return bad(c, "Choose a time in the future. The end has to be later than the start.")
		}
		if most < 1 || most > 500 || each < 1 || each > 120 {
			return bad(c, "Choose at least one day, a maximum of patients and the minutes for one patient.")
		}
		if !e.desk(doc) || a.DB.Int("SELECT COUNT(*) FROM doctors WHERE id=? AND workspace_id=? AND active=1", doc, e.WS) == 0 || a.DB.Int("SELECT COUNT(*) FROM chambers WHERE id=? AND workspace_id=?", ch, e.WS) == 0 {
			return platform.ErrNotFound
		}
		err := a.DB.Tx(func(t *tx) error {
			if t.Int("SELECT COUNT(*) FROM sittings WHERE doctor_id=? AND day=? AND status<>'cancelled' AND start_min<? AND end_min>?", doc, day, to, from) > 0 {
				return no("The doctor has another session at that time.")
			}
			if n, err := t.Changed("INSERT INTO sittings(workspace_id,doctor_id,chamber_id,day,start_min,end_min,starts_at,ends_at,max_patients,minutes,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING", e.WS, doc, ch, day, from, to, unixAt(day, from), unixAt(day, to), most, each, platform.Now()); err != nil || n == 0 {
				if err == nil {
					err = no("A cancelled session starts at that time. Choose another start.")
				}
				return err
			}
			return nil
		})
		if err != nil {
			return speak(c, err)
		}
		s.poke(e.WS, 0)
		return c.Go("/app/sittings?from="+day, "Session added.")
	}))
	a.Member("GET /app/queue", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		id := a.DB.Int("SELECT id FROM sittings s WHERE workspace_id=? AND day=? AND status<>'cancelled' AND "+e.only("doctor_id")+" ORDER BY status IN('open','paused') DESC,status='planned' DESC,start_min LIMIT 1", e.WS, today())
		if id == 0 {
			return c.Fail("/app/sittings", "There is no session today.")
		}
		return c.Go(fmt.Sprintf("/app/queue/%d", id), "")
	}))
	a.Member("GET /app/queue/{id}", "editor", roles(desk, s.queuePage))
	a.Member("POST /app/queue/{id}/next", "editor", roles(desk, func(c *ctx) error {
		r, e, err := s.mine(c, c.ID("id"))
		if err != nil {
			return err
		}
		if _, err := s.next(e.WS, r.I("id")); err != nil {
			return speak(c, err)
		}
		s.moved(e.WS, r.I("id"))
		return c.Go(s.back(c, r.I("id")), "")
	}))
	a.Member("POST /app/queue/{id}/state", "editor", roles(desk, s.sittingState))
	a.Member("POST /app/queue/{id}/book", "editor", roles(desk, s.deskBook))
	a.Member("POST /app/bookings/{id}/step", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		b, err := s.booking(e, c.ID("id"))
		if err != nil {
			return err
		}
		do := c.F("do")
		if do == "cancel_self" {
			return platform.ErrNotFound
		}
		if _, err := s.step(e.WS, b.I("id"), do, c.F("why")); err != nil {
			return speak(c, err)
		}
		if do == "cancel" || do == "priority" || do == "no_show" {
			c.Audit("serial."+do, fmt.Sprintf("%d", b.I("id")))
		}
		s.moved(e.WS, b.I("sitting_id"))
		return c.Go(s.back(c, b.I("sitting_id")), "")
	}))
	a.Member("POST /app/bookings/{id}/move", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		b, err := s.booking(e, c.ID("id"))
		if err != nil {
			return err
		}
		n, err := s.move(e.WS, b.I("id"), atoi(c.F("sitting")), true)
		if err != nil {
			return speak(c, err)
		}
		s.tell(b.I("id"), "moved")
		s.moved(e.WS, b.I("sitting_id"))
		s.moved(e.WS, n.I("sitting_id"))
		return c.Go(s.back(c, b.I("sitting_id")), say(c.Lang, "Moved. The new serial is %s.", n.I("serial")))
	}))
	a.Member("GET /app/bookings/{id}/slip", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		b, err := s.booking(e, c.ID("id"))
		if err != nil {
			return err
		}
		sit, err := s.sitting(a.DB, e.WS, b.I("sitting_id"))
		if err != nil {
			return err
		}
		q, _, err := outlook(a.DB, sit)
		if err != nil {
			return err
		}
		for _, r := range q {
			if r.I("id") == b.I("id") {
				b["eta"] = r["eta"]
			}
		}
		cl, err := s.clinic(e.WS)
		if err != nil {
			return err
		}
		return c.Render("slip", Row{"Title": "Serial slip", "Bk": b, "Sit": sit, "Clinic": cl, "Link": a.Cfg.BaseURL + "/q/" + b.S("token")})
	}))
}

// booking loads a serial that the person may work with.
func (s *service) booking(e eye, id int64) (Row, error) {
	b, err := s.a.DB.One("SELECT b.*,p.name,p.phone,p.born,p.sex,p.erased_at FROM bookings b JOIN patients p ON p.id=b.patient_id WHERE b.id=? AND b.workspace_id=?", id, e.WS)
	if err != nil {
		return nil, err
	}
	if b == nil || !e.desk(b.I("doctor_id")) {
		return nil, platform.ErrNotFound
	}
	b["age"] = ageOf(b)
	return b, nil
}

// back returns to the screen a button was pressed on.
func (s *service) back(c *ctx, sitting int64) string {
	switch c.F("to") {
	case "room":
		return fmt.Sprintf("/app/room?sitting=%d", sitting)
	case "home":
		return "/app"
	}
	return fmt.Sprintf("/app/queue/%d", sitting)
}

// moved refreshes the screens and warns the people whose turn is near.
func (s *service) moved(ws, sitting int64) {
	s.near(ws, sitting)
	s.poke(ws, sitting)
}

func (s *service) queuePage(c *ctx) error {
	sit, e, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	id := sit.I("id")
	doc, err := s.a.Record("doctors", e.WS, sit.I("doctor_id"))
	if err != nil {
		return err
	}
	q, pace, err := outlook(s.a.DB, sit)
	if err != nil {
		return err
	}
	rest, err := s.a.DB.All("SELECT b.*,p.name,p.phone,p.born,p.sex FROM bookings b JOIN patients p ON p.id=b.patient_id WHERE sitting_id=? AND b.status IN('skipped','no_show','done','cancelled') ORDER BY b.status='done',b.serial", id)
	if err != nil {
		return err
	}
	paid := map[int64]Row{}
	ps, err := s.a.DB.All("SELECT y.* FROM payments y JOIN bookings b ON b.id=y.booking_id WHERE b.sitting_id=? ORDER BY y.type='refund'", id)
	if err != nil {
		return err
	}
	for _, p := range ps {
		if p.S("type") == "refund" && paid[p.I("booking_id")] != nil {
			paid[p.I("booking_id")]["refunded"] = int64(1)
		} else {
			paid[p.I("booking_id")] = p
		}
	}
	last := map[int64]string{}
	ls, err := s.a.DB.All("SELECT b.patient_id,MAX(s.day) AS d FROM bookings b JOIN sittings s ON s.id=b.sitting_id WHERE b.doctor_id=?1 AND b.status='done' AND s.day<?2 AND b.patient_id IN(SELECT patient_id FROM bookings WHERE sitting_id=?3) GROUP BY b.patient_id", sit.I("doctor_id"), sit.S("day"), id)
	if err != nil {
		return err
	}
	for _, r := range ls {
		last[r.I("patient_id")] = r.S("d")
	}
	groups := map[string][]Row{}
	for _, b := range append(q, rest...) {
		b["age"] = ageOf(b)
		b["last"] = last[b.I("patient_id")]
		b["fee"] = feeOf(doc, b.S("kind"), b.S("last"), sit.S("day"))
		if p := paid[b.I("id")]; p != nil {
			b["receipt"], b["paid"], b["refunded"] = p.I("id"), p.I("amount"), p["refunded"]
		}
		b["Link"] = s.a.Cfg.BaseURL + "/q/" + b.S("token")
		groups[b.S("status")] = append(groups[b.S("status")], b)
	}
	other, err := s.sittings(e.WS, "s.doctor_id=? AND s.id<>? AND s.ends_at>? AND s.status IN('planned','open') ORDER BY s.day,s.start_min LIMIT 8", sit.I("doctor_id"), id, platform.Now())
	if err != nil {
		return err
	}
	tabs, err := s.sittings(e.WS, "s.day=? AND s.status<>'cancelled' AND "+e.only("s.doctor_id")+" ORDER BY s.start_min,s.id", sit.S("day"))
	if err != nil {
		return err
	}
	taken := len(q) + len(rest) - len(groups["cancelled"])
	d := Row{"Title": "Queue", "Sit": sit, "Doc": doc, "G": groups, "Pace": int64(pace + 0.5), "Other": other, "Tabs": tabs, "Taken": taken, "Left": max(0, int(sit.I("max_patients"))-taken), "Over": sit.S("status") == "ended" || sit.S("status") == "cancelled", "Future": sit.S("day") > today()}
	// people under a phone number
	if raw := c.F("phone"); raw != "" {
		p, ok := phone(raw)
		d["Phone"], d["PhoneOK"] = raw, ok
		if ok {
			d["Phone"] = p
			fam, err := s.a.DB.All("SELECT p.*,(SELECT MAX(s.day) FROM bookings b JOIN sittings s ON s.id=b.sitting_id WHERE b.patient_id=p.id AND b.doctor_id=?1 AND b.status='done') AS last,(SELECT serial FROM bookings b WHERE b.sitting_id=?2 AND b.patient_id=p.id AND b.status<>'cancelled') AS has FROM patients p WHERE p.workspace_id=?3 AND p.phone=?4 AND p.erased_at=0 ORDER BY p.last_at DESC", sit.I("doctor_id"), id, e.WS, p)
			if err != nil {
				return err
			}
			for _, f := range fam {
				f["age"] = ageOf(f)
				f["kind"] = "new"
				if l := f.S("last"); l != "" && sit.S("day") <= addDays(l, int(doc.I("follow_days"))) {
					f["kind"] = "follow"
				}
			}
			d["Family"] = fam
		}
	}
	return c.Render("queue", d)
}

func (s *service) deskBook(c *ctx) error {
	sit, e, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	w := want{Sitting: sit.I("id"), Patient: atoi(c.F("patient")), Name: c.F("name"), Sex: sex(c.F("sex")), Addr: platform.Trunc(200, c.F("address")), Born: born(c.F("age")), Kind: c.F("kind"), Reason: c.F("reason"), Lang: c.F("lang"), Source: "phone", Over: c.F("over") == "1", By: e.UID, Priority: strings.TrimSpace(c.F("priority"))}
	if w.Lang == "" {
		w.Lang = "bn"
	}
	if c.F("here") == "1" {
		if sit.S("day") != today() {
			return bad(c, "Walk-in is possible on the day of the session only.")
		}
		w.Source, w.Arrived = "walkin", true
	}
	p, ok := phone(c.F("phone"))
	if w.Patient == 0 && !ok {
		return bad(c, "Enter a mobile number with 11 digits, for example 01700000000.")
	}
	w.Phone = p
	if w.Email, ok = email(c.F("email")); !ok {
		return bad(c, "The email address is not valid.")
	}
	if c.F("consent") == "1" {
		cl, err := s.clinic(e.WS)
		if err != nil {
			return err
		}
		w.Consent, w.ConsentBy = pick(w.Lang, cl, "consent"), "desk"
	}
	b, err := s.book(e.WS, w)
	if err != nil {
		return speak(c, err)
	}
	if !w.Arrived {
		s.tell(b.I("id"), "booked")
	}
	s.moved(e.WS, sit.I("id"))
	return c.Go(fmt.Sprintf("/app/queue/%d", sit.I("id")), say(c.Lang, "Serial %s is booked.", b.I("serial")))
}

func email(v string) (string, bool) {
	v = strings.ToLower(strings.TrimSpace(v))
	if v == "" {
		return "", true
	}
	u, err := url.Parse("mailto:" + v)
	return v, err == nil && len(v) < 120 && strings.Count(v, "@") == 1 && u.Opaque == v && strings.Contains(v[strings.Index(v, "@"):], ".") && !strings.ContainsAny(v, " \r\n\t<>,;\"")
}

func sex(v string) string {
	if v == "f" || v == "m" || v == "o" {
		return v
	}
	return ""
}

// sittingState starts, pauses, delays, ends, reopens or cancels a session.
func (s *service) sittingState(c *ctx) error {
	sit, e, err := s.mine(c, c.ID("id"))
	if err != nil {
		return err
	}
	id, now, st, do := sit.I("id"), platform.Now(), sit.S("status"), c.F("do")
	msg, over := "", st == "ended" || st == "cancelled"
	run := func(q string, args ...any) error {
		n, err := s.a.DB.Changed("UPDATE sittings SET "+q+" WHERE id=? AND status=?", append(args, id, st)...)
		if err == nil && n == 0 {
			err = bad(c, "Somebody else changed this session. The list was updated.")
		}
		return err
	}
	minutes := atoi(c.F("minutes"))
	switch {
	case do == "start" && !over:
		if sit.S("day") != today() && sit.I("starts_at") > now+6*3600 {
			return bad(c, "This session is on another day.")
		}
		err = run("status='open',started_at=CASE WHEN started_at=0 THEN ? ELSE started_at END,resume_at=0,notice=''", now)
	case do == "pause" && st == "open":
		if minutes < 1 || minutes > 240 {
			return bad(c, "Enter 1 to 240 minutes.")
		}
		err = run("status='paused',resume_at=?,notice=?", now+minutes*60, platform.Trunc(200, c.F("notice")))
	case do == "late" && st == "planned":
		if minutes < 1 || minutes > 360 {
			return bad(c, "Enter 1 to 360 minutes.")
		}
		if err = run("late_min=?,resume_at=?,notice=?", minutes, sit.I("starts_at")+minutes*60, platform.Trunc(200, c.F("notice"))); err == nil {
			msg = say(c.Lang, "Delay saved. %s patients to tell.", s.tellAll(id, "late", "booked"))
		}
	case do == "end" && !over:
		err = speak(c, s.end(e.WS, id))
	case do == "reopen" && st == "ended" && sit.S("day") == today():
		err = run("status='open',ended_at=0")
	case do == "size" && !over:
		n := atoi(c.F("max"))
		if n < 1 || n > 500 {
			return bad(c, "Enter 1 to 500 patients.")
		}
		err = run("max_patients=?", n)
	case do == "cancel" && !over:
		err = s.a.DB.Tx(func(t *tx) error {
			ok, err := cancelSitting(t, e.WS, id, c.F("notice"))
			if err == nil && !ok {
				err = no("This session is over.")
			}
			return err
		})
		if err = speak(c, err); err == nil {
			msg = say(c.Lang, "Session cancelled. %s patients to tell.", s.tellClinicCancelled(id))
		}
	default:
		return bad(c, "This is not possible in the current state of the session.")
	}
	if err != nil {
		return err
	}
	c.Audit("session."+do, fmt.Sprint(id))
	s.moved(e.WS, id)
	return c.Go(s.back(c, id), msg)
}
