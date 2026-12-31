package app

import (
	"encoding/json"
	"fmt"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// seen limits patients to those a person may open: a doctor sees the people who booked with them.
func (e eye) seen() string {
	if e.Role == "manager" {
		return fmt.Sprintf("p.id IN(SELECT patient_id FROM bookings WHERE doctor_id=%d)", e.Doctor)
	}
	return e.only("0")
}

func (s *service) patient(e eye, id int64) (Row, error) {
	p, err := s.a.DB.One("SELECT p.* FROM patients p WHERE p.id=? AND p.workspace_id=? AND p.erased_at=0 AND "+e.seen(), id, e.WS)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, platform.ErrNotFound
	}
	p["age"] = ageOf(p)
	return p, nil
}

// opened writes down who looked at a record. Reloading within five minutes counts once.
func (s *service) opened(c *ctx, patient int64, what string) {
	now := platform.Now()
	_, _ = s.a.DB.Run("INSERT INTO opened(workspace_id,patient_id,user_id,what,ip,created_at) SELECT ?1,?2,?3,?4,?5,?6 WHERE NOT EXISTS(SELECT 1 FROM opened WHERE workspace_id=?1 AND patient_id=?2 AND user_id=?3 AND what=?4 AND created_at>?6-300)", c.WSID(), patient, c.UID(), what, c.IP(), now)
}

var openedName = map[string]string{"record": "Opened the record", "visit": "Opened clinical notes", "print": "Printed a prescription", "export": "Exported the record", "edit": "Changed the contact data"}

// erase removes everything that points to a person. Amounts of money stay for the books, without a name.
func erase(t *tx, ws, id int64) error {
	now := platform.Now()
	for _, q := range []string{
		"DELETE FROM rx WHERE workspace_id=?1 AND visit_id IN(SELECT id FROM visits WHERE patient_id=?2)",
		"DELETE FROM visits WHERE workspace_id=?1 AND patient_id=?2",
		"DELETE FROM messages WHERE workspace_id=?1 AND patient_id=?2",
		"DELETE FROM opened WHERE workspace_id=?1 AND patient_id=?2",
		"UPDATE payments SET reason='' WHERE workspace_id=?1 AND booking_id IN(SELECT id FROM bookings WHERE patient_id=?2)",
		"UPDATE bookings SET reason='',priority_reason='',token=lower(hex(randomblob(16))),status=CASE WHEN status IN('done','no_show','cancelled') THEN status ELSE 'cancelled' END WHERE workspace_id=?1 AND patient_id=?2",
	} {
		if _, err := t.Run(q, ws, id); err != nil {
			return err
		}
	}
	_, err := t.Run("UPDATE patients SET name='',phone='',email='',born=0,sex='',address='',consent_at=0,consent_by='',consent_text='',erased_at=? WHERE id=? AND workspace_id=?", now, id, ws)
	return err
}

// forgetOld erases patients whose last booking is older than the clinic wants to keep.
func (s *service) forgetOld(ws int64) error {
	return s.a.DB.Tx(func(t *tx) error {
		n := t.Int("SELECT retention_months FROM clinics WHERE workspace_id=?", ws)
		if n == 0 {
			return nil
		}
		cut := at(platform.Now()).AddDate(0, -int(n), 0)
		rs, err := t.All("SELECT id FROM patients p WHERE workspace_id=? AND erased_at=0 AND last_at<? AND NOT EXISTS(SELECT 1 FROM bookings b JOIN sittings s ON s.id=b.sitting_id WHERE b.patient_id=p.id AND s.day>=?) LIMIT 500", ws, cut.Unix(), cut.Format("2006-01-02"))
		if err != nil {
			return err
		}
		for _, r := range rs {
			if err := erase(t, ws, r.I("id")); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *service) patientRoutes() {
	a := s.a
	a.Member("GET /app/patients", "editor", roles(desk, func(c *ctx) error {
		e, q, pg := s.eye(c), c.F("q"), max(1, atoi(c.F("page")))
		cond, args := e.seen()+" AND p.erased_at=0", []any{e.WS}
		if q != "" {
			like := "%" + toASCII.Replace(q) + "%"
			if p, ok := phone(q); ok {
				like = p
			}
			cond += " AND (p.name LIKE ? OR p.name LIKE ? OR p.phone LIKE ?)"
			args = append(args, "%"+q+"%", like, like)
		}
		rs, err := a.DB.All("SELECT p.*,(SELECT COUNT(*) FROM bookings b WHERE b.patient_id=p.id AND b.status='done' AND "+e.only("b.doctor_id")+") AS visits,(SELECT MAX(s.day) FROM bookings b JOIN sittings s ON s.id=b.sitting_id WHERE b.patient_id=p.id AND b.status='done' AND "+e.only("b.doctor_id")+") AS last FROM patients p WHERE p.workspace_id=? AND "+cond+" ORDER BY p.last_at DESC,p.id DESC LIMIT 41 OFFSET ?", append(args, (pg-1)*40)...)
		if err != nil {
			return err
		}
		more := len(rs) > 40
		if more {
			rs = rs[:40]
		}
		for _, r := range rs {
			r["age"] = ageOf(r)
		}
		return c.Render("patients", Row{"Title": "Patients", "Rows": rs, "Q": q, "Page": pg, "Prev": pg - 1, "Next": pg + 1, "More": more})
	}))
	a.Member("GET /app/patients/{id}", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		p, err := s.patient(e, c.ID("id"))
		if err != nil {
			return err
		}
		bs, err := a.DB.All("SELECT b.*,s.day,s.start_min,d.name AS doctor,d.name_bn AS doctor_bn,v.id AS visit_id,y.amount AS paid,y.id AS receipt FROM bookings b JOIN sittings s ON s.id=b.sitting_id JOIN doctors d ON d.id=b.doctor_id LEFT JOIN visits v ON v.booking_id=b.id LEFT JOIN payments y ON y.booking_id=b.id AND y.type='fee' WHERE b.patient_id=? AND b.workspace_id=? AND "+e.only("b.doctor_id")+" ORDER BY s.day DESC,s.start_min DESC LIMIT 100", p.I("id"), e.WS)
		if err != nil {
			return err
		}
		for _, b := range bs {
			b["open"] = b.I("visit_id") > 0 && e.notes(b.I("doctor_id"))
		}
		fam := []Row{}
		if p.S("phone") != "" {
			if fam, err = a.DB.All("SELECT p.* FROM patients p WHERE p.workspace_id=? AND p.phone=? AND p.id<>? AND p.erased_at=0 AND "+e.seen()+" ORDER BY p.name", e.WS, p.S("phone"), p.I("id")); err != nil {
				return err
			}
		}
		for _, f := range fam {
			f["age"] = ageOf(f)
		}
		s.opened(c, p.I("id"), "record")
		log := []Row{}
		if e.Role != "editor" {
			if log, err = a.DB.All("SELECT o.*,u.name FROM opened o LEFT JOIN users u ON u.id=o.user_id WHERE o.workspace_id=? AND o.patient_id=? ORDER BY o.id DESC LIMIT 60", e.WS, p.I("id")); err != nil {
				return err
			}
		}
		for _, l := range log {
			l["did"] = openedName[l.S("what")]
		}
		return c.Render("patient", Row{"Title": p.S("name"), "P": p, "Rows": bs, "Family": fam, "Log": log, "Notes": e.Role != "editor"})
	}))
	a.Member("POST /app/patients/{id}", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		p, err := s.patient(e, c.ID("id"))
		if err != nil {
			return err
		}
		num, ok := phone(c.F("phone"))
		if !ok || c.F("name") == "" {
			return bad(c, "Enter a name and a mobile number with 11 digits.")
		}
		mail, ok := email(c.F("email"))
		if !ok {
			return bad(c, "The email address is not valid.")
		}
		b := p.I("born")
		if c.F("age") != p.S("age") {
			b = born(c.F("age"))
		}
		if _, err := a.DB.Run("UPDATE patients SET name=?,phone=?,email=?,born=?,sex=?,address=? WHERE id=? AND workspace_id=? AND erased_at=0", platform.Trunc(80, c.F("name")), num, mail, b, sex(c.F("sex")), platform.Trunc(200, c.F("address")), p.I("id"), e.WS); err != nil {
			return err
		}
		s.opened(c, p.I("id"), "edit")
		return c.Go("/app/patients/"+p.S("id"), "Saved.")
	}))
	a.Member("GET /app/patients/{id}/export.json", "owner", func(c *ctx) error {
		e := s.eye(c)
		p, err := s.patient(e, c.ID("id"))
		if err != nil {
			return err
		}
		out := Row{"patient": p, "exported_at": at(platform.Now()).Format("2006-01-02 15:04")}
		for k, q := range map[string]string{
			"bookings":      "SELECT b.serial,b.kind,b.status,b.source,b.reason,b.priority_reason,s.day,d.name AS doctor FROM bookings b JOIN sittings s ON s.id=b.sitting_id JOIN doctors d ON d.id=b.doctor_id WHERE b.patient_id=? AND b.workspace_id=? ORDER BY s.day",
			"visits":        "SELECT v.*,d.name AS doctor FROM visits v JOIN doctors d ON d.id=v.doctor_id WHERE v.patient_id=? AND v.workspace_id=? ORDER BY v.id",
			"prescriptions": "SELECT r.visit_id,r.medicine,r.dose,r.timing,r.days FROM rx r JOIN visits v ON v.id=r.visit_id WHERE v.patient_id=? AND v.workspace_id=? ORDER BY r.id",
			"payments":      "SELECT y.receipt_no,y.type,y.fee,y.discount,y.reason,y.amount,y.method,y.day FROM payments y JOIN bookings b ON b.id=y.booking_id WHERE b.patient_id=? AND b.workspace_id=? ORDER BY y.id",
			"messages":      "SELECT kind,channel,address,body,status,created_at FROM messages WHERE patient_id=? AND workspace_id=? ORDER BY id",
			"opened_by":     "SELECT u.name,o.what,o.created_at FROM opened o LEFT JOIN users u ON u.id=o.user_id WHERE o.patient_id=? AND o.workspace_id=? ORDER BY o.id",
		} {
			if out[k], err = a.DB.All(q, p.I("id"), e.WS); err != nil {
				return err
			}
		}
		s.opened(c, p.I("id"), "export")
		c.Audit("patient.export", p.S("id"))
		c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="patient-`+p.S("id")+`.json"`)
		enc := json.NewEncoder(c.W)
		enc.SetIndent("", "  ")
		return enc.Encode(out)
	})
	a.Member("POST /app/patients/{id}/erase", "owner", func(c *ctx) error {
		e := s.eye(c)
		p, err := s.patient(e, c.ID("id"))
		if err != nil {
			return err
		}
		if c.F("sure") != "1" {
			return bad(c, "Tick the box to confirm.")
		}
		err = a.DB.Tx(func(t *tx) error {
			if t.Int("SELECT COUNT(*) FROM bookings WHERE patient_id=? AND status IN('called','in_room')", p.I("id")) > 0 {
				return no("The patient is with the doctor. Finish the visit first.")
			}
			return erase(t, e.WS, p.I("id"))
		})
		if err != nil {
			return speak(c, err)
		}
		c.Audit("patient.erase", p.S("id"))
		s.poke(e.WS, 0)
		return c.Go("/app/patients", "The record was erased.")
	})
}
