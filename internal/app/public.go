package app

import (
	"fmt"
	"time"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// open finds the public page of a clinic and sets its language for new visitors.
func (s *service) open(c *ctx) (Row, error) {
	cl, err := s.a.DB.One("SELECT c.*,w.name FROM clinics c JOIN workspaces w ON w.id=c.workspace_id AND w.status='active' WHERE c.slug=? AND c.public=1", c.R.PathValue("slug"))
	if err != nil {
		return nil, err
	}
	if cl == nil {
		return nil, platform.ErrNotFound
	}
	if !c.Picked {
		c.Lang = cl.S("lang")
	}
	return cl, nil
}

// free lists the coming sessions of a doctor with the places left.
func (s *service) free(ws, doctor int64, n int) ([]Row, error) {
	rs, err := s.sittings(ws, "s.doctor_id=? AND s.ends_at>? AND s.status IN('planned','open','paused') ORDER BY s.starts_at LIMIT ?", doctor, platform.Now(), n)
	for _, r := range rs {
		r["left"] = max(0, r.I("max_patients")-r.I("taken"))
		if r.I("left") > 0 {
			q, pace, err := outlook(s.a.DB, r)
			if err != nil {
				return nil, err
			}
			// a place at the end of the queue
			m := forecast(r, append(q, Row{"id": int64(-1), "status": "booked", "kind": "new"}), pace, platform.Now())
			t := m[-1].At
			r["eta"] = t - t%300
		}
	}
	return rs, err
}

func (s *service) publicRoutes() {
	a := s.a
	a.Public("GET /find", func(c *ctx) error {
		q, sp, area := c.F("q"), c.F("speciality"), c.F("area")
		cond, args := "", []any{platform.Now()}
		if q != "" {
			cond += " AND (d.name LIKE ? OR d.name_bn LIKE ? OR w.name LIKE ? OR c.name_bn LIKE ?)"
			l := "%" + platform.Trunc(60, q) + "%"
			args = append(args, l, l, l, l)
		}
		if sp != "" {
			cond += " AND d.speciality=?"
			args = append(args, sp)
		}
		if area != "" {
			cond += " AND EXISTS(SELECT 1 FROM schedules r JOIN chambers h ON h.id=r.chamber_id WHERE r.doctor_id=d.id AND h.area=?)"
			args = append(args, area)
		}
		rs, err := a.DB.All(`SELECT d.*,c.slug,w.name AS clinic,c.name_bn AS clinic_bn,
(SELECT group_concat(DISTINCT h.area) FROM schedules r JOIN chambers h ON h.id=r.chamber_id WHERE r.doctor_id=d.id) AS area,
(SELECT group_concat(DISTINCT CASE WHEN h.area_bn='' THEN h.area ELSE h.area_bn END) FROM schedules r JOIN chambers h ON h.id=r.chamber_id WHERE r.doctor_id=d.id) AS area_bn,
(SELECT MIN(s.starts_at) FROM sittings s WHERE s.doctor_id=d.id AND s.status IN('planned','open','paused') AND s.ends_at>? AND (SELECT COUNT(*) FROM bookings b WHERE b.sitting_id=s.id AND b.status<>'cancelled')<s.max_patients) AS next_at
FROM doctors d JOIN clinics c ON c.workspace_id=d.workspace_id AND c.public=1 JOIN workspaces w ON w.id=d.workspace_id AND w.status='active' WHERE d.active=1`+cond+" ORDER BY next_at IS NULL,next_at,d.id LIMIT 60", args...)
		if err != nil {
			return err
		}
		for _, r := range rs {
			if r.I("next_at") > 0 {
				r["next_day"] = dayOf(r.I("next_at"))
			}
		}
		areas, err := a.DB.All("SELECT h.area,MAX(h.area_bn) AS area_bn FROM chambers h JOIN clinics c ON c.workspace_id=h.workspace_id AND c.public=1 JOIN schedules r ON r.chamber_id=h.id WHERE h.area<>'' GROUP BY h.area ORDER BY h.area")
		if err != nil {
			return err
		}
		return c.Render("find", Row{"Title": "Find a doctor", "Rows": rs, "Q": q, "Speciality": sp, "Area": area, "Areas": areas, "Specialities": specialities})
	})
	a.Public("GET /c/{slug}", func(c *ctx) error {
		cl, err := s.open(c)
		if err != nil {
			return err
		}
		ds, err := a.DB.All("SELECT * FROM doctors WHERE workspace_id=? AND active=1 ORDER BY id", cl.I("workspace_id"))
		if err != nil {
			return err
		}
		for _, d := range ds {
			if d["Free"], err = s.free(cl.I("workspace_id"), d.I("id"), 3); err != nil {
				return err
			}
		}
		hs, err := a.DB.All("SELECT * FROM chambers WHERE workspace_id=? AND EXISTS(SELECT 1 FROM schedules r WHERE r.chamber_id=chambers.id) ORDER BY name", cl.I("workspace_id"))
		if err != nil {
			return err
		}
		return c.Render("place", Row{"Title": pick(c.Lang, cl, "name"), "Clinic": cl, "Doctors": ds, "Chambers": hs, "About": platform.Trunc(180, pick(c.Lang, cl, "about"))})
	})
	a.Public("GET /c/{slug}/{doctor}", func(c *ctx) error {
		cl, err := s.open(c)
		if err != nil {
			return err
		}
		d, err := a.DB.One("SELECT * FROM doctors WHERE id=? AND workspace_id=? AND active=1", c.ID("doctor"), cl.I("workspace_id"))
		if err != nil {
			return err
		}
		if d == nil {
			return platform.ErrNotFound
		}
		free, err := s.free(cl.I("workspace_id"), d.I("id"), 8)
		if err != nil {
			return err
		}
		week, err := a.DB.All("SELECT r.*,h.name AS chamber,h.name_bn AS chamber_bn,h.area,h.area_bn FROM schedules r JOIN chambers h ON h.id=r.chamber_id WHERE r.doctor_id=? ORDER BY (weekday+1)%7,start_min", d.I("id"))
		if err != nil {
			return err
		}
		pickID := atoi(c.F("session"))
		if pickID == 0 {
			for _, r := range free {
				if r.I("left") > 0 {
					pickID = r.I("id")
					break
				}
			}
		}
		return c.Render("doctor", Row{"Title": pick(c.Lang, d, "name"), "Clinic": cl, "D": d, "Free": free, "Week": week, "Pick": pickID, "About": pick(c.Lang, d, "name") + ", " + c.T(d.S("speciality"))})
	})
	a.Public("POST /c/{slug}/{doctor}", func(c *ctx) error {
		cl, err := s.open(c)
		if err != nil {
			return err
		}
		ws := cl.I("workspace_id")
		if c.F("website") != "" {
			return c.Go("/find", "")
		}
		if !a.Allow("book:"+c.IP(), 25, time.Hour) {
			return bad(c, "Too many bookings from this connection. Please call the chamber.")
		}
		p, ok := phone(c.F("phone"))
		if !ok {
			return bad(c, "Enter a mobile number with 11 digits, for example 01700000000.")
		}
		if c.F("name") == "" || born(c.F("age")) == 0 {
			return bad(c, "Enter the name and the age of the patient.")
		}
		mail, ok := email(c.F("email"))
		if !ok {
			return bad(c, "The email address is not valid.")
		}
		if c.F("consent") != "1" {
			return bad(c, "Please agree that the clinic may keep the data for this appointment.")
		}
		if !a.Allow(fmt.Sprintf("bookp:%d:%s", ws, p), 6, 24*time.Hour) {
			return bad(c, "This number booked many serials today. Please call the chamber.")
		}
		b, err := s.book(ws, want{Sitting: atoi(c.F("session")), Doctor: c.ID("doctor"), Name: c.F("name"), Phone: p, Email: mail, Born: born(c.F("age")), Kind: c.F("kind"), Reason: c.F("reason"), Source: "online", Lang: c.Lang, Consent: pick(c.Lang, cl, "consent"), ConsentBy: "online"})
		if err != nil {
			return speak(c, err)
		}
		s.tell(b.I("id"), "booked")
		s.notify(ws, b.I("doctor_id"), "New online booking: serial %s", b.I("serial"), fmt.Sprintf("/app/queue/%d", b.I("sitting_id")))
		s.poke(ws, b.I("sitting_id"))
		return c.Go("/q/"+b.S("token"), "Your serial is booked. Keep this page open or save the link.")
	})
	a.Public("GET /q/{token}", func(c *ctx) error {
		b, sit, cl, err := s.link(c)
		if err != nil {
			return err
		}
		d := Row{"Title": "Your serial", "Bk": b, "Sit": sit, "Clinic": cl, "Link": a.Cfg.BaseURL + "/q/" + b.S("token"), "Stream": "/q/" + b.S("token") + "/live"}
		q, pace, err := outlook(a.DB, sit)
		if err != nil {
			return err
		}
		d["Pace"] = int64(pace + 0.5)
		for _, r := range q {
			if st := r.S("status"); st == "in_room" || st == "called" {
				d["Now"] = r.I("serial")
			}
			if r.I("id") == b.I("id") {
				b["eta"], b["ahead"] = r["eta"], r["ahead"]
				if t := r.I("eta") - 20*60; t > platform.Now() {
					b["leave"] = t
				}
			}
		}
		if st := b.S("status"); st == "booked" || st == "no_show" || (st == "cancelled" && b.S("cancelled_by") == "clinic") {
			free, err := s.free(b.I("workspace_id"), b.I("doctor_id"), 8)
			if err != nil {
				return err
			}
			other := []Row{}
			for _, r := range free {
				if r.I("id") != sit.I("id") && r.I("left") > 0 {
					other = append(other, r)
				}
			}
			d["Other"] = other
		}
		return c.Render("follow", d)
	})
	a.Public("GET /q/{token}/live", func(c *ctx) error {
		b, _, _, err := s.link(c)
		if err != nil {
			return err
		}
		if !a.Allow("live:"+c.IP(), 240, time.Hour) {
			return bad(c, "Too many requests. Try again later.")
		}
		a.Hub.Stream(c.W, c.R, "sit:"+b.S("sitting_id"))
		return nil
	})
	a.Public("POST /q/{token}", func(c *ctx) error {
		b, _, _, err := s.link(c)
		if err != nil {
			return err
		}
		if !a.Allow("change:"+c.IP(), 30, time.Hour) {
			return bad(c, "Too many requests. Try again later.")
		}
		ws, id, self := b.I("workspace_id"), b.I("id"), "/q/"+b.S("token")
		if c.F("do") == "cancel" {
			if b.S("status") != "booked" {
				return bad(c, "This serial can no longer be cancelled here. Please call the chamber.")
			}
			if _, err := s.step(ws, id, "cancel_self", ""); err != nil {
				return speak(c, err)
			}
			s.moved(ws, b.I("sitting_id"))
			return c.Go(self, "Your serial is cancelled. Thank you for telling us.")
		}
		if b.I("moved") >= 5 {
			return bad(c, "This serial was moved many times. Please call the chamber.")
		}
		n, err := s.move(ws, id, atoi(c.F("session")), false)
		if err != nil {
			return speak(c, err)
		}
		s.tell(id, "moved")
		s.moved(ws, b.I("sitting_id"))
		s.moved(ws, n.I("sitting_id"))
		return c.Go(self, say(c.Lang, "Moved. The new serial is %s.", n.I("serial")))
	})
	a.Public("GET /tv/{token}", func(c *ctx) error {
		cl, err := s.screen(c)
		if err != nil {
			return err
		}
		if l := c.F("l"); platform.Langs[l] {
			c.Lang = l
		} else {
			c.Lang = cl.S("tv_lang")
		}
		room := atoi(c.F("chamber"))
		rs, err := s.sittings(cl.I("workspace_id"), "s.day=? AND s.status IN('open','paused','planned') AND (?=0 OR s.chamber_id=?) AND s.starts_at<? ORDER BY s.status='planned',s.start_min,s.id LIMIT 4", today(), room, room, platform.Now()+3*3600)
		if err != nil {
			return err
		}
		for _, r := range rs {
			q, _, err := outlook(a.DB, r)
			if err != nil {
				return err
			}
			next := []Row{}
			for _, b := range q {
				switch b.S("status") {
				case "called":
					// the number, and a mark that changes with every call. No names on this screen.
					r["Called"], r["Mark"] = b.I("serial"), fmt.Sprintf("%d-%d-%d", b.I("id"), b.I("called_at"), b.I("calls"))
				case "in_room":
					r["Inside"] = b.I("serial")
				case "arrived":
					if len(next) < 6 {
						next = append(next, Row{"serial": b.I("serial")})
					}
				}
			}
			r["Next"] = next
		}
		hs, err := a.DB.All("SELECT id,name,name_bn FROM chambers WHERE workspace_id=? ORDER BY name", cl.I("workspace_id"))
		if err != nil {
			return err
		}
		return c.Render("tv", Row{"Title": "Waiting room", "Clinic": cl, "Rows": rs, "Chambers": hs, "Room": room, "Stream": "/tv/" + cl.S("tv_token") + "/live", "Now": platform.Now(), "Day": today(), "Self": "/tv/" + cl.S("tv_token")})
	})
	a.Public("GET /tv/{token}/live", func(c *ctx) error {
		cl, err := s.screen(c)
		if err != nil {
			return err
		}
		a.Hub.Stream(c.W, c.R, "tv:"+cl.S("workspace_id"))
		return nil
	})
}

func (s *service) screen(c *ctx) (Row, error) {
	cl, err := s.a.DB.One("SELECT c.*,w.name FROM clinics c JOIN workspaces w ON w.id=c.workspace_id AND w.status='active' WHERE c.tv_token=?", c.R.PathValue("token"))
	if err == nil && cl == nil {
		err = platform.ErrNotFound
	}
	return cl, err
}

// link loads what a patient sees behind a private link.
func (s *service) link(c *ctx) (b, sit, cl Row, err error) {
	b, err = s.a.DB.One("SELECT b.*,p.name FROM bookings b JOIN patients p ON p.id=b.patient_id WHERE b.token=? AND p.erased_at=0", c.R.PathValue("token"))
	if err == nil && b == nil {
		err = platform.ErrNotFound
	}
	if err != nil {
		return
	}
	if !c.Picked {
		c.Lang = b.S("lang")
	}
	if sit, err = s.sitting(s.a.DB, b.I("workspace_id"), b.I("sitting_id")); err != nil {
		return
	}
	cl, err = s.clinic(b.I("workspace_id"))
	return
}

// notify tells the desk and the doctor, each in their own language and without names of patients.
func (s *service) notify(ws, doctor int64, text string, n int64, href string) {
	rs, _ := s.a.DB.All("SELECT u.id,u.lang FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=?1 AND (m.role IN('owner','editor') OR u.id=(SELECT user_id FROM doctors WHERE id=?2))", ws, doctor)
	for _, r := range rs {
		s.a.Notify(r.I("id"), say(r.S("lang"), text, n), href)
	}
}
