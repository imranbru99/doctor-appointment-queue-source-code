package app

import (
	"fmt"
	"slices"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// guardChambers keeps a chamber that is still used by a schedule or a session.
func (s *service) guardChambers() {
	_, _ = s.a.DB.Exec(`CREATE TRIGGER IF NOT EXISTS chamber_used BEFORE DELETE ON chambers WHEN EXISTS(SELECT 1 FROM sittings WHERE chamber_id=OLD.id) OR EXISTS(SELECT 1 FROM schedules WHERE chamber_id=OLD.id) BEGIN SELECT RAISE(ABORT,'chamber is in use'); END`)
}

// cancelSitting cancels a session and every open serial in it.
func cancelSitting(t *tx, ws, id int64, why string) (bool, error) {
	n, err := t.Changed("UPDATE sittings SET status='cancelled',notice=?,ended_at=?,resume_at=0 WHERE id=? AND workspace_id=? AND status IN('planned','open','paused')", platform.Trunc(200, why), platform.Now(), id, ws)
	if err != nil || n == 0 {
		return false, err
	}
	if t.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND status='in_room'", id) > 0 {
		return false, no("Finish the patient in the room first.")
	}
	_, err = t.Run("UPDATE bookings SET status='cancelled',cancelled_by='clinic' WHERE sitting_id=? AND status IN('booked','arrived','called','skipped')", id)
	return true, err
}

func (s *service) setupRoutes() {
	a := s.a
	a.Member("GET /app/doctors", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		rs, err := a.DB.All("SELECT d.*,u.name AS login,(SELECT COUNT(*) FROM schedules r WHERE r.doctor_id=d.id) AS days FROM doctors d LEFT JOIN users u ON u.id=d.user_id WHERE d.workspace_id=? ORDER BY d.active DESC,d.id", e.WS)
		if err != nil {
			return err
		}
		off, err := a.DB.All("SELECT h.*,d.name AS doctor,d.name_bn AS doctor_bn FROM holidays h LEFT JOIN doctors d ON d.id=h.doctor_id WHERE h.workspace_id=? AND h.to_day>=? ORDER BY from_day", e.WS, today())
		if err != nil {
			return err
		}
		cl, err := s.clinic(e.WS)
		if err != nil {
			return err
		}
		return c.Render("doctors", Row{"Title": "Doctors", "Rows": rs, "Off": off, "Today": today(), "Clinic": cl, "Mine": e.Doctor})
	}))
	form := func(c *ctx, d Row) error {
		ws := c.WSID()
		rules, err := a.DB.All("SELECT r.*,h.name AS chamber,h.name_bn AS chamber_bn FROM schedules r JOIN chambers h ON h.id=r.chamber_id WHERE r.workspace_id=? AND r.doctor_id=? ORDER BY (weekday+1)%7,start_min", ws, d.I("id"))
		if err != nil {
			return err
		}
		chambers, err := a.DB.All("SELECT * FROM chambers WHERE workspace_id=? ORDER BY name", ws)
		if err != nil {
			return err
		}
		logins, err := a.DB.All("SELECT u.id,u.name FROM members m JOIN users u ON u.id=m.user_id WHERE m.workspace_id=? AND m.role IN('manager','owner') ORDER BY u.name", ws)
		if err != nil {
			return err
		}
		title := "New doctor"
		if d.I("id") > 0 {
			title = pick(c.Lang, d, "name")
		}
		return c.Render("doctor_edit", Row{"Title": title, "D": d, "Rules": rules, "Chambers": chambers, "Logins": logins, "Specialities": specialities, "Week": []int64{6, 0, 1, 2, 3, 4, 5}, "Edit": c.Can("owner")})
	}
	a.Member("GET /app/doctors/new", "owner", func(c *ctx) error {
		return form(c, Row{"follow_days": int64(30), "active": int64(1), "fee_new": int64(80000), "fee_follow": int64(50000), "fee_report": int64(0)})
	})
	a.Member("GET /app/doctors/{id}", "editor", roles(desk, func(c *ctx) error {
		d, err := a.Record("doctors", c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		return form(c, d)
	}))
	a.Member("POST /app/doctors", "owner", func(c *ctx) error {
		ws, id := c.WSID(), atoi(c.F("id"))
		if c.F("name") == "" {
			return bad(c, "Enter the name of the doctor.")
		}
		if !slices.Contains(specialities, c.F("speciality")) {
			return bad(c, "Choose a speciality.")
		}
		rec := Row{"user_id": atoi(c.F("user_id")), "speciality": c.F("speciality"), "follow_days": min(max(atoi(c.F("follow_days")), 0), 365), "active": boolean(c.F("active"))}
		for _, k := range []string{"name", "name_bn", "degrees", "degrees_bn", "reg_no", "about", "about_bn"} {
			rec[k] = platform.Trunc(600, c.F(k))
		}
		for _, k := range []string{"fee_new", "fee_follow", "fee_report"} {
			v, ok := money(c.F(k))
			if !ok {
				return bad(c, "Enter the fee as an amount in taka.")
			}
			rec[k] = v
		}
		if u := rec.I("user_id"); u > 0 && a.DB.Int("SELECT COUNT(*) FROM members WHERE workspace_id=? AND user_id=? AND role IN('manager','owner')", ws, u) == 0 {
			return bad(c, "Choose a login with the role Doctor.")
		}
		lim, limited := a.PlanOf(c.WS).Limits["doctors"]
		err := a.DB.Tx(func(t *tx) error {
			if rec.I("user_id") > 0 && t.Int("SELECT COUNT(*) FROM doctors WHERE workspace_id=? AND user_id=? AND id<>?", ws, rec.I("user_id"), id) > 0 {
				return no("This login belongs to another doctor already.")
			}
			if rec.I("active") == 1 && limited && lim >= 0 && t.Int("SELECT COUNT(*) FROM doctors WHERE workspace_id=? AND active=1 AND id<>?", ws, id) >= lim {
				return no("Your plan includes %s doctors. Upgrade to add more.", lim)
			}
			if id > 0 {
				if t.Int("SELECT COUNT(*) FROM doctors WHERE id=? AND workspace_id=?", id, ws) == 0 {
					return platform.ErrNotFound
				}
				for k, v := range rec {
					if _, err := t.Run("UPDATE doctors SET "+k+"=? WHERE id=?", v, id); err != nil {
						return err
					}
				}
				return nil
			}
			rec["workspace_id"], rec["created_at"] = ws, platform.Now()
			var err error
			id, err = t.Insert("doctors", rec)
			return err
		})
		if err != nil {
			return speak(c, err)
		}
		c.Audit("doctor.save", fmt.Sprint(id))
		s.poke(ws, 0)
		return c.Go(fmt.Sprintf("/app/doctors/%d", id), "Saved.")
	})
	a.Member("POST /app/doctors/{id}/schedule", "owner", func(c *ctx) error {
		ws, id := c.WSID(), c.ID("id")
		from, ok1 := parseMinute(c.F("from"))
		to, ok2 := parseMinute(c.F("to"))
		most, each, chamber := atoi(c.F("max")), atoi(c.F("minutes")), atoi(c.F("chamber"))
		_ = c.R.ParseForm()
		days := c.R.PostForm["weekday"]
		if !ok1 || !ok2 || to <= from {
			return bad(c, "The end has to be later than the start.")
		}
		if len(days) == 0 || most < 1 || most > 500 || each < 1 || each > 120 {
			return bad(c, "Choose at least one day, a maximum of patients and the minutes for one patient.")
		}
		err := a.DB.Tx(func(t *tx) error {
			if t.Int("SELECT COUNT(*) FROM doctors WHERE id=? AND workspace_id=?", id, ws) == 0 || t.Int("SELECT COUNT(*) FROM chambers WHERE id=? AND workspace_id=?", chamber, ws) == 0 {
				return platform.ErrNotFound
			}
			for _, d := range days {
				wd := atoi(d)
				if wd < 0 || wd > 6 {
					return platform.ErrNotFound
				}
				if t.Int("SELECT COUNT(*) FROM schedules WHERE doctor_id=? AND weekday=? AND start_min<? AND end_min>?", id, wd, to, from) > 0 {
					return no("The doctor has another session at that time.")
				}
				if _, err := t.Insert("schedules", Row{"workspace_id": ws, "doctor_id": id, "chamber_id": chamber, "weekday": wd, "start_min": from, "end_min": to, "max_patients": most, "minutes": each, "created_at": platform.Now()}); err != nil {
					return err
				}
			}
			return plan(t, ws)
		})
		if err != nil {
			return speak(c, err)
		}
		c.Audit("doctor.schedule", c.R.PathValue("id"))
		s.poke(ws, 0)
		return c.Go("/app/doctors/"+c.R.PathValue("id")+"#week", "Session added to the week.")
	})
	a.Member("POST /app/schedule/{id}/delete", "owner", func(c *ctx) error {
		ws, id := c.WSID(), c.ID("id")
		r, err := a.Record("schedules", ws, id)
		if err != nil {
			return err
		}
		left := int64(0)
		err = a.DB.Tx(func(t *tx) error {
			if _, err := t.Run("DELETE FROM schedules WHERE id=? AND workspace_id=?", id, ws); err != nil {
				return err
			}
			// sessions with serials stay until somebody cancels them on purpose
			if _, err := t.Run("DELETE FROM sittings WHERE schedule_id=? AND workspace_id=? AND status='planned' AND last_serial=0", id, ws); err != nil {
				return err
			}
			left = t.Int("SELECT COUNT(*) FROM sittings WHERE schedule_id=? AND workspace_id=? AND status='planned'", id, ws)
			return nil
		})
		if err != nil {
			return err
		}
		s.poke(ws, 0)
		msg := c.T("Removed from the week.")
		if left > 0 {
			msg += " " + say(c.Lang, "%s sessions with serials stay. Cancel them under Sessions if needed.", left)
		}
		return c.Go("/app/doctors/"+r.S("doctor_id")+"#week", msg)
	})
	a.Member("POST /app/holidays", "editor", roles(counter, func(c *ctx) error {
		ws, doc, from, to := c.WSID(), atoi(c.F("doctor")), c.F("from"), c.F("to")
		if to == "" {
			to = from
		}
		if !validDay(from) || !validDay(to) || to < from || from < today() || to > addDays(from, 90) {
			return bad(c, "Choose days from today on, 90 days at most.")
		}
		ids := []int64{}
		err := a.DB.Tx(func(t *tx) error {
			if doc > 0 && t.Int("SELECT COUNT(*) FROM doctors WHERE id=? AND workspace_id=?", doc, ws) == 0 {
				return platform.ErrNotFound
			}
			if _, err := t.Insert("holidays", Row{"workspace_id": ws, "doctor_id": doc, "from_day": from, "to_day": to, "reason": platform.Trunc(160, c.F("reason")), "created_at": platform.Now()}); err != nil {
				return err
			}
			rs, err := t.All("SELECT id FROM sittings WHERE workspace_id=? AND day BETWEEN ? AND ? AND (?=0 OR doctor_id=?) AND status IN('planned','open','paused')", ws, from, to, doc, doc)
			if err != nil {
				return err
			}
			for _, r := range rs {
				if ok, err := cancelSitting(t, ws, r.I("id"), c.F("reason")); err != nil {
					return err
				} else if ok {
					ids = append(ids, r.I("id"))
				}
			}
			return nil
		})
		if err != nil {
			return speak(c, err)
		}
		n := 0
		for _, id := range ids {
			n += s.tellClinicCancelled(id)
			s.poke(ws, id)
		}
		c.Audit("holiday.add", from+" "+to)
		return c.Go("/app/doctors", say(c.Lang, "Holiday saved. %s sessions cancelled, %s patients to tell.", len(ids), n))
	}))
	a.Member("POST /app/holidays/{id}/delete", "editor", roles(counter, func(c *ctx) error {
		ws := c.WSID()
		err := a.DB.Tx(func(t *tx) error {
			h, err := t.One("DELETE FROM holidays WHERE id=? AND workspace_id=? RETURNING *", c.ID("id"), ws)
			if err != nil {
				return err
			}
			if h == nil {
				return platform.ErrNotFound
			}
			// sessions without serials can simply come back
			if _, err := t.Run("DELETE FROM sittings WHERE workspace_id=? AND day BETWEEN ? AND ? AND (?=0 OR doctor_id=?) AND status='cancelled' AND last_serial=0", ws, h.S("from_day"), h.S("to_day"), h.I("doctor_id"), h.I("doctor_id")); err != nil {
				return err
			}
			return plan(t, ws)
		})
		if err != nil {
			return err
		}
		s.poke(ws, 0)
		return c.Go("/app/doctors", "Holiday removed. Sessions with cancelled serials stay cancelled.")
	}))
	a.Member("GET /app/clinic", "owner", func(c *ctx) error {
		cl, err := s.clinic(c.WSID())
		if err != nil {
			return err
		}
		has := cl.S("sms_secret") != ""
		delete(cl, "sms_secret")
		return c.Render("clinic", Row{"Title": "Clinic", "Clinic": cl, "HasSecret": has, "Base": a.Cfg.BaseURL})
	})
	a.Member("POST /app/clinic", "owner", func(c *ctx) error {
		cl, err := s.clinic(c.WSID())
		if err != nil {
			return err
		}
		set := Row{}
		switch c.F("part") {
		case "page":
			slug := slugOf(c.F("slug"))
			if a.DB.Int("SELECT COUNT(*) FROM clinics WHERE slug=? AND workspace_id<>?", slug, c.WSID()) > 0 {
				return bad(c, "This web address is taken. Choose another one.")
			}
			set = Row{"slug": slug, "public": boolean(c.F("public")), "lang": langOf(c.F("lang")), "receipt_note": platform.Trunc(200, c.F("receipt_note"))}
			for _, k := range []string{"name_bn", "about", "about_bn", "phone"} {
				set[k] = platform.Trunc(800, c.F(k))
			}
			if n := platform.Trunc(80, c.F("name")); n != "" {
				if _, err := a.DB.Run("UPDATE workspaces SET name=? WHERE id=?", n, c.WSID()); err != nil {
					return err
				}
			}
		case "data":
			set = Row{"retention_months": min(max(atoi(c.F("retention_months")), 0), 240)}
			if n := set.I("retention_months"); n > 0 && n < 6 {
				return bad(c, "Keep records for at least 6 months, or enter 0 to keep them until you erase them.")
			}
			for k, d := range map[string]string{"consent": consentEn, "consent_bn": consentBn} {
				set[k] = platform.Trunc(1200, c.F(k))
				if set.S(k) == "" {
					set[k] = d
				}
			}
		case "sms":
			u := c.F("sms_url")
			if u != "" && !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://") {
				return bad(c, "The address must start with https://")
			}
			set = Row{"sms_url": u, "sms_on": boolean(c.F("sms_on"))}
			if c.F("sms_secret") != "" {
				set["sms_secret"] = a.Seal(c.F("sms_secret"))
			} else if u != cl.S("sms_url") {
				set["sms_secret"] = "" // never use a stored secret for another address
			}
		case "tv":
			set = Row{"tv_lang": langOf(c.F("tv_lang"))}
			if c.F("renew") == "1" {
				set["tv_token"] = platform.Token(16)
			}
		default:
			return platform.ErrNotFound
		}
		for k, v := range set {
			if _, err := a.DB.Run("UPDATE clinics SET "+k+"=? WHERE workspace_id=?", v, c.WSID()); err != nil {
				return err
			}
		}
		c.Audit("clinic."+c.F("part"), "")
		s.poke(c.WSID(), 0)
		return c.Go("/app/clinic", "Saved.")
	})
}

func (s *service) tellClinicCancelled(sitting int64) int {
	rs, _ := s.a.DB.All("SELECT id FROM bookings WHERE sitting_id=? AND status='cancelled' AND cancelled_by='clinic' ORDER BY serial", sitting)
	for _, r := range rs {
		s.tell(r.I("id"), "cancelled")
	}
	return len(rs)
}

func boolean(v string) int64 {
	if v == "1" || v == "on" {
		return 1
	}
	return 0
}

func langOf(v string) string {
	if v == "en" {
		return "en"
	}
	return "bn"
}
