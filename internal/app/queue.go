package app

import (
	"errors"
	"math"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// behind is how many waiting people go before somebody who was skipped or came late.
const behind = 2

// queueSQL lists everybody who is still to be seen, in the order in which they are called.
const queueSQL = `SELECT b.*,p.name,p.phone,p.born,p.sex,p.email FROM bookings b JOIN patients p ON p.id=b.patient_id
WHERE b.sitting_id=? AND b.status IN('in_room','called','arrived','booked')
ORDER BY CASE b.status WHEN 'in_room' THEN 0 WHEN 'called' THEN 1 ELSE 2 END, (b.priority=1 AND b.status='arrived') DESC, b.pos, b.id`

// weight compares a visit with a normal one. Showing a report takes about half as long.
func weight(kind string) float64 {
	if kind == "report" {
		return 0.5
	}
	return 1
}

// paceOf estimates the minutes for one patient. The planned minutes count like
// three patients, so that the first quick or slow visit does not turn the board
// upside down. After that the last eight real visits decide. A forgotten click
// cannot count for more than four planned visits.
func paceOf(planned float64, real []float64) float64 {
	planned = math.Max(planned, 1)
	if len(real) > 8 {
		real = real[len(real)-8:]
	}
	sum := planned * 3
	for _, m := range real {
		sum += math.Min(math.Max(m, planned/4), planned*4)
	}
	return sum / float64(3+len(real))
}

// place is the outlook for one person in the queue.
type place struct {
	At    int64 // when they will probably be called
	Ahead int   // people before them
}

// forecast walks through the queue and adds up the time. People who have not
// arrived count half while the session runs, because some of them never come.
func forecast(sit Row, queue []Row, pace float64, now int64) map[int64]place {
	t := float64(max(now, sit.I("starts_at"), sit.I("resume_at")))
	running := sit.I("started_at") > 0
	if running {
		t = float64(max(now, sit.I("resume_at")))
	}
	out := map[int64]place{}
	for i, b := range queue {
		out[b.I("id")] = place{int64(t), i}
		need := pace * 60 * weight(b.S("kind"))
		switch {
		case b.S("status") == "in_room":
			need = math.Max(need-float64(now-b.I("called_at")), 60)
		case b.S("status") == "booked" && running:
			need /= 2
		}
		t += need
	}
	return out
}

// real returns the minutes of the visits finished in a session, oldest first.
func realTimes(db reader, sitting int64) ([]float64, error) {
	rs, err := db.All("SELECT called_at,out_at,kind FROM bookings WHERE sitting_id=? AND status='done' AND called_at>0 AND out_at>called_at ORDER BY out_at", sitting)
	out := []float64{}
	for _, r := range rs {
		out = append(out, float64(r.I("out_at")-r.I("called_at"))/60/weight(r.S("kind")))
	}
	return out, err
}

// outlook loads the queue of a session with the expected times.
func outlook(db reader, sit Row) ([]Row, float64, error) {
	q, err := db.All(queueSQL, sit.I("id"))
	if err != nil {
		return nil, 0, err
	}
	real, err := realTimes(db, sit.I("id"))
	if err != nil {
		return nil, 0, err
	}
	pace := paceOf(float64(sit.I("minutes")), real)
	m := forecast(sit, q, pace, platform.Now())
	for _, b := range q {
		p := m[b.I("id")]
		b["eta"], b["ahead"], b["age"] = p.At-p.At%300, int64(p.Ahead), ageOf(b)
	}
	return q, pace, nil
}

// want is a request for a serial.
type want struct {
	Sitting, Doctor, Patient      int64 // Patient 0 looks for the name under the phone number
	Name, Phone, Email, Sex, Addr string
	Born                          int64
	Kind, Reason, Source, Lang    string
	Priority                      string // the reason, empty for a normal serial
	Over, Arrived                 bool   // more than the maximum; already in the waiting room
	By                            int64
	Consent, ConsentBy            string
}

var kinds = []string{"new", "follow", "report"}

// findPatient returns the person with this name under a phone number.
func findPatient(db reader, ws int64, phone, name string) (Row, error) {
	rs, err := db.All("SELECT * FROM patients WHERE workspace_id=? AND phone=? AND erased_at=0 ORDER BY id", ws, phone)
	if err != nil {
		return nil, err
	}
	key := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
	for _, r := range rs {
		if key(r.S("name")) == key(name) {
			return r, nil
		}
	}
	return nil, nil
}

// book gives out the next serial. Everything happens in one transaction, so two
// people can never hold the same number and the maximum cannot be passed.
func (s *service) book(ws int64, w want) (Row, error) {
	w.Name = platform.Trunc(80, strings.Join(strings.Fields(w.Name), " "))
	if w.Patient == 0 && w.Name == "" {
		return nil, no("Enter the name of the patient.")
	}
	if w.Kind != "follow" && w.Kind != "report" {
		w.Kind = "new"
	}
	if w.Lang != "en" {
		w.Lang = "bn"
	}
	now, out := platform.Now(), Row(nil)
	if err := s.a.Spend(ws, "serials", 1); err != nil {
		if w.Source == "online" {
			return nil, no("Online booking is closed at the moment. Please call the chamber.")
		}
		var spent platform.UserError
		if errors.As(err, &spent) {
			return nil, no("The serials of your plan for this month are used up. The clinic admin can upgrade under Billing.")
		}
		return nil, err
	}
	err := s.a.DB.Tx(func(t *tx) error {
		sit, err := s.takeSerial(t, ws, w.Sitting, w.Over)
		if err != nil {
			return err
		}
		if w.Doctor > 0 && sit.I("doctor_id") != w.Doctor {
			return platform.ErrNotFound
		}
		pid := w.Patient
		if pid > 0 {
			if t.Int("SELECT COUNT(*) FROM patients WHERE id=? AND workspace_id=? AND erased_at=0", pid, ws) == 0 {
				return platform.ErrNotFound
			}
		} else {
			p, err := findPatient(t, ws, w.Phone, w.Name)
			if err != nil {
				return err
			}
			if p != nil {
				pid = p.I("id")
			} else if pid, err = t.Insert("patients", Row{"workspace_id": ws, "name": w.Name, "phone": w.Phone, "email": w.Email, "born": w.Born, "sex": w.Sex, "address": w.Addr, "last_at": now, "created_at": now}); err != nil {
				return err
			}
		}
		if t.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND patient_id=? AND status<>'cancelled'", w.Sitting, pid) > 0 {
			return no("This patient already has a serial in this session.")
		}
		if w.Source == "online" && t.Int("SELECT COUNT(*) FROM bookings b JOIN patients p ON p.id=b.patient_id WHERE b.sitting_id=? AND p.phone=? AND b.status<>'cancelled'", w.Sitting, w.Phone) >= 4 {
			return no("Four serials are already booked with this number in this session. Please call the chamber for more.")
		}
		// a stranger who knows a name and a phone number must not add to the stored record
		if w.Source == "online" {
			w.Born, w.Email, w.Sex = 0, "", ""
		}
		if _, err := t.Run("UPDATE patients SET last_at=?1, born=CASE WHEN born=0 THEN ?2 ELSE born END, email=CASE WHEN email='' THEN ?3 ELSE email END, sex=CASE WHEN sex='' THEN ?4 ELSE sex END WHERE id=?5", now, w.Born, w.Email, w.Sex, pid); err != nil {
			return err
		}
		if w.Consent != "" {
			if _, err := t.Run("UPDATE patients SET consent_at=?,consent_by=?,consent_text=? WHERE id=? AND consent_at=0", now, w.ConsentBy, w.Consent, pid); err != nil {
				return err
			}
		}
		n := sit.I("last_serial")
		b := Row{"workspace_id": ws, "sitting_id": w.Sitting, "doctor_id": sit.I("doctor_id"), "patient_id": pid, "serial": n, "pos": float64(n), "token": platform.Token(16), "kind": w.Kind, "source": w.Source, "lang": w.Lang, "reason": platform.Trunc(300, w.Reason), "created_by": w.By, "created_at": now}
		if w.Priority != "" {
			b["priority"], b["priority_reason"] = 1, platform.Trunc(120, w.Priority)
		}
		if w.Arrived {
			b["status"], b["arrived_at"] = "arrived", now
		}
		id, err := t.Insert("bookings", b)
		if err != nil {
			return err
		}
		out, err = t.One("SELECT * FROM bookings WHERE id=?", id)
		return err
	})
	if err != nil {
		s.a.Meter(ws, "serials", -1)
		return nil, err
	}
	return out, nil
}

// takeSerial counts the session up by one when there is room and returns it.
func (s *service) takeSerial(t *tx, ws, sitting int64, over bool) (Row, error) {
	sit, err := t.One("SELECT * FROM sittings WHERE id=? AND workspace_id=?", sitting, ws)
	if err != nil {
		return nil, err
	}
	if sit == nil {
		return nil, platform.ErrNotFound
	}
	if st := sit.S("status"); st == "cancelled" || st == "ended" || (!over && sit.I("ends_at") < platform.Now()) {
		return nil, no("This session takes no more serials.")
	}
	if !over && t.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND status<>'cancelled'", sitting) >= sit.I("max_patients") {
		return nil, no("This session is full. Please choose another one.")
	}
	return t.One("UPDATE sittings SET last_serial=last_serial+1 WHERE id=? RETURNING *", sitting)
}

// move puts a booking into another session of the same doctor. The private link stays.
func (s *service) move(ws, booking, sitting int64, over bool) (Row, error) {
	var out Row
	err := s.a.DB.Tx(func(t *tx) error {
		b, err := t.One("SELECT * FROM bookings WHERE id=? AND workspace_id=?", booking, ws)
		if err != nil {
			return err
		}
		if b == nil {
			return platform.ErrNotFound
		}
		if b.S("status") != "booked" && b.S("status") != "no_show" && (b.S("status") != "cancelled" || b.S("cancelled_by") != "clinic") {
			return no("This serial can no longer be moved.")
		}
		if b.I("sitting_id") == sitting {
			return no("Choose another session.")
		}
		to, err := s.takeSerial(t, ws, sitting, over)
		if err != nil {
			return err
		}
		if to.I("doctor_id") != b.I("doctor_id") {
			return no("Choose a session of the same doctor.")
		}
		if t.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND patient_id=? AND status<>'cancelled'", sitting, b.I("patient_id")) > 0 {
			return no("This patient already has a serial in this session.")
		}
		n := to.I("last_serial")
		if _, err := t.Run("UPDATE bookings SET sitting_id=?,serial=?,pos=?,status='booked',cancelled_by='',moved=moved+1 WHERE id=?", sitting, n, n, booking); err != nil {
			return err
		}
		out, err = t.One("SELECT * FROM bookings WHERE id=?", booking)
		return err
	})
	return out, err
}

// after returns the position behind the next two waiting people.
func after(t *tx, sitting, self int64, own float64) (float64, error) {
	rs, err := t.All("SELECT pos FROM bookings WHERE sitting_id=? AND status='arrived' AND priority=0 AND id<>? ORDER BY pos,id LIMIT ?", sitting, self, behind+1)
	if err != nil || len(rs) == 0 {
		return own, err
	}
	pos := func(i int) float64 { f, _ := rs[i]["pos"].(float64); return f }
	if len(rs) <= behind {
		return math.Max(own, pos(len(rs)-1)+0.5), nil
	}
	return math.Max(own, (pos(behind-1)+pos(behind))/2), nil
}

// step changes the state of one serial. It returns the new record.
func (s *service) step(ws, id int64, do, why string) (Row, error) {
	var out Row
	now := platform.Now()
	err := s.a.DB.Tx(func(t *tx) error {
		b, err := t.One("SELECT b.*,s.status AS sit_status,s.started_at,s.ends_at,p.erased_at FROM bookings b JOIN sittings s ON s.id=b.sitting_id JOIN patients p ON p.id=b.patient_id WHERE b.id=? AND b.workspace_id=?", id, ws)
		if err != nil {
			return err
		}
		if b == nil || b.I("erased_at") > 0 {
			return platform.ErrNotFound
		}
		st, sit := b.S("status"), b.I("sitting_id")
		live := b.S("sit_status") != "ended" && b.S("sit_status") != "cancelled"
		if !live {
			return no("This session is over.")
		}
		set := func(q string, args ...any) error {
			_, err := t.Run("UPDATE bookings SET "+q+" WHERE id=?", append(args, id)...)
			return err
		}
		is := func(list ...string) bool {
			for _, l := range list {
				if l == st {
					return true
				}
			}
			return false
		}
		refuse := no("Serial %s is already in another state. The list was updated.", b.I("serial"))
		switch do {
		case "arrive", "return":
			if !is("booked", "skipped", "no_show") {
				return refuse
			}
			pos, _ := b["pos"].(float64)
			gone := t.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND priority=0 AND status IN('called','in_room','done') AND pos>?", sit, pos)
			if gone > 0 || st == "skipped" {
				if pos, err = after(t, sit, id, pos); err != nil {
					return err
				}
			}
			err = set("status='arrived',pos=?,arrived_at=CASE WHEN arrived_at=0 THEN ? ELSE arrived_at END,called_at=0", pos, now)
		case "in":
			if !is("called", "arrived") {
				return refuse
			}
			if r, _ := t.One("SELECT serial FROM bookings WHERE sitting_id=? AND status='in_room'", sit); r != nil {
				return no("Serial %s is still with the doctor.", r.I("serial"))
			}
			if err = s.start(t, sit, now); err == nil {
				err = set("status='in_room',in_at=?,called_at=CASE WHEN called_at=0 THEN ? ELSE called_at END", now, now)
			}
		case "again":
			if !is("called") {
				return refuse
			}
			err = set("calls=calls+1")
		case "done":
			if !is("in_room") {
				return refuse
			}
			err = set("status='done',out_at=?", now)
		case "skip":
			if !is("called", "arrived") {
				return refuse
			}
			err = set("status='skipped',called_at=0")
		case "no_show":
			if !is("booked", "called", "skipped") {
				return refuse
			}
			err = set("status='no_show',called_at=0")
		case "cancel", "cancel_self":
			if !is("booked", "arrived", "skipped", "no_show") {
				return refuse
			}
			by := "desk"
			if do == "cancel_self" {
				by = "patient"
			}
			err = set("status='cancelled',cancelled_by=?", by)
		case "priority":
			if why = strings.TrimSpace(why); why == "" {
				return no("Write the reason for the priority.")
			}
			if !is("booked", "arrived", "skipped") {
				return refuse
			}
			err = set("priority=1,priority_reason=?", platform.Trunc(120, why))
		case "normal":
			err = set("priority=0,priority_reason=''")
		default:
			return platform.ErrNotFound
		}
		if err != nil {
			return err
		}
		out, err = t.One("SELECT * FROM bookings WHERE id=?", id)
		return err
	})
	return out, err
}

func (s *service) start(t *tx, sit, now int64) error {
	_, err := t.Run("UPDATE sittings SET status='open',started_at=CASE WHEN started_at=0 THEN ? ELSE started_at END,resume_at=0,notice='' WHERE id=? AND status IN('planned','paused')", now, sit)
	return err
}

// next calls the first person in the waiting room. Only one serial can be in the
// called state, so two people pressing the button together call one patient.
func (s *service) next(ws, sitting int64) (Row, error) {
	var out Row
	err := s.a.DB.Tx(func(t *tx) error {
		sit, err := t.One("SELECT * FROM sittings WHERE id=? AND workspace_id=?", sitting, ws)
		if err != nil {
			return err
		}
		if sit == nil {
			return platform.ErrNotFound
		}
		if sit.S("status") == "ended" || sit.S("status") == "cancelled" {
			return no("This session is over.")
		}
		if r, _ := t.One("SELECT serial FROM bookings WHERE sitting_id=? AND status='called'", sitting); r != nil {
			return no("Serial %s is called already. Send the patient in or skip first.", r.I("serial"))
		}
		b, err := t.One("SELECT id FROM bookings WHERE sitting_id=? AND status='arrived' ORDER BY priority DESC,pos,id LIMIT 1", sitting)
		if err != nil {
			return err
		}
		if b == nil {
			return no("Nobody is waiting.")
		}
		if err := s.start(t, sitting, platform.Now()); err != nil {
			return err
		}
		out, err = t.One("UPDATE bookings SET status='called',called_at=?,calls=calls+1 WHERE id=? RETURNING *", platform.Now(), b.I("id"))
		return err
	})
	return out, err
}

// end finishes a session. People who never came are marked as such.
func (s *service) end(ws, sitting int64) error {
	return s.a.DB.Tx(func(t *tx) error {
		n := t.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND workspace_id=? AND status IN('arrived','called','in_room')", sitting, ws)
		if n > 0 {
			return no("%s people are still waiting or with the doctor.", n)
		}
		done, err := t.Changed("UPDATE sittings SET status='ended',ended_at=?,notice='',resume_at=0 WHERE id=? AND workspace_id=? AND status IN('planned','open','paused')", platform.Now(), sitting, ws)
		if err != nil {
			return err
		}
		if done == 0 {
			return no("This session is over.")
		}
		_, err = t.Run("UPDATE bookings SET status='no_show' WHERE sitting_id=? AND status IN('booked','skipped')", sitting)
		return err
	})
}

// closeOld finishes sessions that nobody closed on their day.
func (s *service) closeOld(ws int64) error {
	return s.a.DB.Tx(func(t *tx) error {
		rs, err := t.All("SELECT id,ends_at FROM sittings WHERE workspace_id=? AND ends_at<? AND status IN('planned','open','paused')", ws, platform.Now()-8*3600)
		for _, r := range rs {
			if _, err := t.Run("UPDATE bookings SET status=CASE WHEN status='in_room' THEN 'done' ELSE 'no_show' END,out_at=CASE WHEN status='in_room' THEN ? ELSE out_at END WHERE sitting_id=? AND status IN('booked','skipped','arrived','called','in_room')", r.I("ends_at"), r.I("id")); err != nil {
				return err
			}
			if _, err := t.Run("UPDATE sittings SET status='ended',ended_at=ends_at,notice='' WHERE id=?", r.I("id")); err != nil {
				return err
			}
		}
		return err
	})
}

// plan creates the sessions of the next three weeks from the weekly schedule.
func (s *service) plan(ws int64) error {
	return s.a.DB.Tx(func(t *tx) error { return plan(t, ws) })
}

func plan(t *tx, ws int64) error {
	rules, err := t.All("SELECT r.* FROM schedules r JOIN doctors d ON d.id=r.doctor_id AND d.active=1 WHERE r.workspace_id=?", ws)
	if err != nil {
		return err
	}
	off, err := t.All("SELECT * FROM holidays WHERE workspace_id=?", ws)
	if err != nil {
		return err
	}
	now := platform.Now()
	for i := range 22 {
		day := addDays(dayOf(now), i)
		wd := int64(at(unixAt(day, 720)).Weekday())
		for _, r := range rules {
			if r.I("weekday") != wd || closedOn(off, r.I("doctor_id"), day) || unixAt(day, r.I("end_min")) < now {
				continue
			}
			if _, err := t.Run("INSERT INTO sittings(workspace_id,doctor_id,chamber_id,schedule_id,day,start_min,end_min,starts_at,ends_at,max_patients,minutes,created_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(doctor_id,day,start_min) DO NOTHING", ws, r.I("doctor_id"), r.I("chamber_id"), r.I("id"), day, r.I("start_min"), r.I("end_min"), unixAt(day, r.I("start_min")), unixAt(day, r.I("end_min")), r.I("max_patients"), r.I("minutes"), now); err != nil {
				return err
			}
		}
	}
	return nil
}

func closedOn(off []Row, doctor int64, day string) bool {
	for _, h := range off {
		if (h.I("doctor_id") == 0 || h.I("doctor_id") == doctor) && h.S("from_day") <= day && day <= h.S("to_day") {
			return true
		}
	}
	return false
}

// feeOf returns the fee of a visit. The follow-up fee needs a visit to the same doctor within the days the doctor allows.
func feeOf(doctor Row, kind, lastDay, day string) int64 {
	switch {
	case kind == "report":
		return doctor.I("fee_report")
	case kind == "follow" && lastDay != "" && day <= addDays(lastDay, int(doctor.I("follow_days"))):
		return doctor.I("fee_follow")
	}
	return doctor.I("fee_new")
}

// lastVisit returns the day of the last finished visit before a session.
func lastVisit(db reader, patient, doctor int64, before string) string {
	r, _ := db.One("SELECT MAX(s.day) AS d FROM bookings b JOIN sittings s ON s.id=b.sitting_id WHERE b.patient_id=? AND b.doctor_id=? AND b.status='done' AND s.day<?", patient, doctor, before)
	return r.S("d")
}
