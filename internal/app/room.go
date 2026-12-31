package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

var visitText = []string{"bp", "pulse", "temp", "weight", "spo2", "complaint", "findings", "diagnosis", "notes", "tests", "advice"}

// chart loads everything the doctor needs for one patient: this visit and the earlier ones.
func (s *service) chart(e eye, b Row) (Row, error) {
	v, err := s.a.DB.One("SELECT * FROM visits WHERE booking_id=? AND workspace_id=?", b.I("id"), e.WS)
	if err != nil {
		return nil, err
	}
	rx := []Row{}
	if v != nil {
		if rx, err = s.a.DB.All("SELECT * FROM rx WHERE visit_id=? ORDER BY id", v.I("id")); err != nil {
			return nil, err
		}
	} else {
		v = Row{}
	}
	past, err := s.a.DB.All("SELECT v.*,s.day,d.name AS doctor,d.name_bn AS doctor_bn FROM visits v JOIN bookings b ON b.id=v.booking_id JOIN sittings s ON s.id=b.sitting_id JOIN doctors d ON d.id=v.doctor_id WHERE v.patient_id=? AND v.workspace_id=? AND v.booking_id<>? AND "+e.only("v.doctor_id")+" ORDER BY s.day DESC,v.id DESC LIMIT 20", b.I("patient_id"), e.WS, b.I("id"))
	if err != nil {
		return nil, err
	}
	for _, p := range past {
		if p["rx"], err = s.a.DB.All("SELECT * FROM rx WHERE visit_id=? ORDER BY id", p.I("id")); err != nil {
			return nil, err
		}
	}
	pads, err := s.a.DB.All("SELECT * FROM pads WHERE doctor_id=? AND workspace_id=? ORDER BY body", b.I("doctor_id"), e.WS)
	if err != nil {
		return nil, err
	}
	kinds := map[string][]Row{}
	for _, p := range pads {
		kinds[p.S("kind")] = append(kinds[p.S("kind")], p)
	}
	return Row{"Bk": b, "V": v, "Rx": rx, "Past": past, "Pads": kinds, "Write": e.Doctor > 0 && e.Doctor == b.I("doctor_id"), "Blank": max(1, 3-len(rx))}, nil
}

// clinical loads a serial whose notes the person may read.
func (s *service) clinical(c *ctx, id int64) (Row, eye, error) {
	e := s.eye(c)
	b, err := s.booking(e, id)
	if err == nil && (!e.notes(b.I("doctor_id")) || b.I("erased_at") > 0) {
		err = platform.ErrNotFound
	}
	return b, e, err
}

func (s *service) roomRoutes() {
	a := s.a
	a.Member("GET /app/room", "manager", roles(medical, func(c *ctx) error {
		e := s.eye(c)
		if e.Doctor == 0 {
			return c.Render("room", Row{"Title": "My room", "NoDoctor": true})
		}
		id := atoi(c.F("sitting"))
		if id == 0 {
			id = a.DB.Int("SELECT id FROM sittings WHERE workspace_id=? AND doctor_id=? AND day=? AND status<>'cancelled' ORDER BY status IN('open','paused') DESC,status='planned' DESC,start_min LIMIT 1", e.WS, e.Doctor, today())
		}
		if id == 0 {
			return c.Render("room", Row{"Title": "My room", "None": true})
		}
		sit, err := s.sitting(a.DB, e.WS, id)
		if err != nil {
			return err
		}
		if sit.I("doctor_id") != e.Doctor {
			return platform.ErrNotFound
		}
		q, pace, err := outlook(a.DB, sit)
		if err != nil {
			return err
		}
		d := Row{}
		var called Row
		wait, coming := []Row{}, 0
		for _, b := range q {
			switch b.S("status") {
			case "in_room":
				if d, err = s.chart(e, b); err != nil {
					return err
				}
				s.opened(c, b.I("patient_id"), "visit")
			case "called":
				called = b
			case "arrived":
				wait = append(wait, b)
			default:
				coming++
			}
		}
		d["Title"], d["Sit"], d["Called"], d["Wait"], d["Coming"], d["Pace"] = "My room", sit, called, wait, coming, int64(pace+0.5)
		d["Seen"] = a.DB.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND status='done'", id)
		d["Over"] = sit.S("status") == "ended" || sit.S("status") == "cancelled"
		return c.Render("room", d)
	}))
	a.Member("GET /app/visit/{id}", "manager", roles(medical, func(c *ctx) error {
		b, e, err := s.clinical(c, c.ID("id"))
		if err != nil {
			return err
		}
		d, err := s.chart(e, b)
		if err != nil {
			return err
		}
		s.opened(c, b.I("patient_id"), "visit")
		d["Title"] = "Visit"
		return c.Render("visit", d)
	}))
	a.Member("POST /app/visit/{id}", "manager", roles(medical, func(c *ctx) error {
		b, e, err := s.clinical(c, c.ID("id"))
		if err != nil {
			return err
		}
		if e.Doctor == 0 || e.Doctor != b.I("doctor_id") {
			return platform.ErrForbidden
		}
		if b.S("status") != "in_room" && b.S("status") != "done" {
			return bad(c, "Notes can be written when the patient is in the room.")
		}
		if err := s.saveVisit(c, e, b); err != nil {
			return err
		}
		do, sit := c.F("do"), b.I("sitting_id")
		if do == "print" {
			return c.Go(fmt.Sprintf("/app/visit/%d/print", b.I("id")), "")
		}
		if b.S("status") == "in_room" && (do == "done" || do == "next") {
			if _, err := s.step(e.WS, b.I("id"), "done", ""); err != nil {
				return speak(c, err)
			}
			if do == "next" {
				if _, err := s.next(e.WS, sit); err != nil {
					s.moved(e.WS, sit)
					if t, ok := err.(trouble); ok {
						return c.Go(fmt.Sprintf("/app/room?sitting=%d", sit), say(c.Lang, t.text, t.args...))
					}
					return err
				}
			}
			s.moved(e.WS, sit)
			return c.Go(fmt.Sprintf("/app/room?sitting=%d", sit), "Visit saved.")
		}
		if b.S("status") == "in_room" {
			return c.Go(fmt.Sprintf("/app/room?sitting=%d", sit), "Visit saved.")
		}
		return c.Go(fmt.Sprintf("/app/visit/%d", b.I("id")), "Visit saved.")
	}))
	a.Member("GET /app/visit/{id}/print", "manager", roles(medical, func(c *ctx) error {
		b, e, err := s.clinical(c, c.ID("id"))
		if err != nil {
			return err
		}
		d, err := s.chart(e, b)
		if err != nil {
			return err
		}
		doc, err := a.Record("doctors", e.WS, b.I("doctor_id"))
		if err != nil {
			return err
		}
		sit, err := s.sitting(a.DB, e.WS, b.I("sitting_id"))
		if err != nil {
			return err
		}
		cl, err := s.clinic(e.WS)
		if err != nil {
			return err
		}
		s.opened(c, b.I("patient_id"), "print")
		d["Title"], d["Doc"], d["Sit"], d["Clinic"] = "Prescription", doc, sit, cl
		return c.Render("rx", d)
	}))
	a.Member("GET /app/pad", "manager", roles(medical, func(c *ctx) error {
		e := s.eye(c)
		if e.Doctor == 0 {
			return c.Render("room", Row{"Title": "Prescription pad", "NoDoctor": true})
		}
		doc, err := a.Record("doctors", e.WS, e.Doctor)
		if err != nil {
			return err
		}
		rs, err := a.DB.All("SELECT * FROM pads WHERE doctor_id=? AND workspace_id=? ORDER BY body", e.Doctor, e.WS)
		if err != nil {
			return err
		}
		m := map[string][]Row{}
		for _, r := range rs {
			m[r.S("kind")] = append(m[r.S("kind")], r)
		}
		return c.Render("pad", Row{"Title": "Prescription pad", "Doc": doc, "Pads": m})
	}))
	a.Member("POST /app/pad", "manager", roles(medical, func(c *ctx) error {
		e, kind := s.eye(c), c.F("kind")
		if e.Doctor == 0 {
			return platform.ErrForbidden
		}
		if kind == "head" {
			mm := func(k string) int64 { return min(max(atoi(c.F(k)), 0), 120) }
			if _, err := a.DB.Run("UPDATE doctors SET head_on=?,head_left=?,head_right=?,foot=?,m_top=?,m_right=?,m_bottom=?,m_left=? WHERE id=? AND workspace_id=?", boolean(c.F("head_on")), platform.Trunc(500, c.F("head_left")), platform.Trunc(500, c.F("head_right")), platform.Trunc(300, c.F("foot")), mm("m_top"), mm("m_right"), mm("m_bottom"), mm("m_left"), e.Doctor, e.WS); err != nil {
				return err
			}
			return c.Go("/app/pad", "Saved.")
		}
		if !slices.Contains([]string{"medicine", "advice", "test"}, kind) {
			return platform.ErrNotFound
		}
		if c.F("body") == "" {
			return bad(c, "Write a text first.")
		}
		if a.DB.Int("SELECT COUNT(*) FROM pads WHERE doctor_id=?", e.Doctor) >= 600 {
			return bad(c, "The pad is full. Delete entries you no longer use.")
		}
		r := Row{"workspace_id": e.WS, "doctor_id": e.Doctor, "kind": kind, "body": platform.Trunc(300, c.F("body")), "created_at": platform.Now()}
		if kind == "medicine" {
			for _, k := range []string{"dose", "timing", "days"} {
				r[k] = platform.Trunc(80, c.F(k))
			}
		}
		if _, err := a.DB.Insert("pads", r); err != nil {
			return err
		}
		return c.Go("/app/pad", "Saved.")
	}))
	a.Member("POST /app/pad/{id}/delete", "manager", roles(medical, func(c *ctx) error {
		e := s.eye(c)
		n, err := a.DB.Changed("DELETE FROM pads WHERE id=? AND doctor_id=? AND workspace_id=? AND doctor_id>0", c.ID("id"), e.Doctor, e.WS)
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		return c.Go("/app/pad", "Deleted.")
	}))
}

func (s *service) saveVisit(c *ctx, e eye, b Row) error {
	follow := c.F("follow_day")
	if follow != "" && !validDay(follow) {
		return bad(c, "Choose a valid date for the next visit.")
	}
	_ = c.R.ParseForm()
	f := c.R.PostForm
	get := func(k string, i int) string {
		if i < len(f[k]) {
			return platform.Trunc(160, strings.TrimSpace(f[k][i]))
		}
		return ""
	}
	return s.a.DB.Tx(func(t *tx) error {
		now := platform.Now()
		if _, err := t.Run("INSERT INTO visits(workspace_id,booking_id,doctor_id,patient_id,updated_at,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT(booking_id) DO NOTHING", e.WS, b.I("id"), b.I("doctor_id"), b.I("patient_id"), now, now); err != nil {
			return err
		}
		v := t.Int("SELECT id FROM visits WHERE booking_id=?", b.I("id"))
		args, sets := []any{}, []string{}
		for _, k := range visitText {
			sets, args = append(sets, k+"=?"), append(args, platform.Trunc(4000, c.F(k)))
		}
		if _, err := t.Run("UPDATE visits SET "+strings.Join(sets, ",")+",follow_day=?,updated_at=? WHERE id=?", append(args, follow, now, v)...); err != nil {
			return err
		}
		if _, err := t.Run("DELETE FROM rx WHERE visit_id=?", v); err != nil {
			return err
		}
		for i := range min(len(f["medicine"]), 40) {
			if get("medicine", i) == "" {
				continue
			}
			if _, err := t.Insert("rx", Row{"workspace_id": e.WS, "visit_id": v, "medicine": get("medicine", i), "dose": get("dose", i), "timing": get("timing", i), "days": get("days", i)}); err != nil {
				return err
			}
		}
		return nil
	})
}
