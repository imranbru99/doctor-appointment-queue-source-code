// Package app contains the product modules: sessions, serials, queue, visits, fees and messages.
package app

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
	tx  = platform.Tx
)

// reader is the pool or a transaction. Helpers that take a reader never touch the pool on their own.
type reader interface {
	All(string, ...any) ([]Row, error)
	One(string, ...any) (Row, error)
	Int(string, ...any) int64
}

type service struct{ a *platform.App }

const schema = `
CREATE TABLE IF NOT EXISTS clinics(workspace_id INTEGER PRIMARY KEY, slug TEXT NOT NULL UNIQUE, name_bn TEXT NOT NULL DEFAULT '', about TEXT NOT NULL DEFAULT '', about_bn TEXT NOT NULL DEFAULT '', phone TEXT NOT NULL DEFAULT '', public INTEGER NOT NULL DEFAULT 1, lang TEXT NOT NULL DEFAULT 'bn', consent TEXT NOT NULL DEFAULT '', consent_bn TEXT NOT NULL DEFAULT '', retention_months INTEGER NOT NULL DEFAULT 0, tv_token TEXT NOT NULL UNIQUE, tv_lang TEXT NOT NULL DEFAULT 'bn', receipt_note TEXT NOT NULL DEFAULT '', sms_url TEXT NOT NULL DEFAULT '', sms_secret TEXT NOT NULL DEFAULT '', sms_on INTEGER NOT NULL DEFAULT 0, last_receipt INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS doctors(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL DEFAULT 0, name TEXT NOT NULL, name_bn TEXT NOT NULL DEFAULT '', speciality TEXT NOT NULL, degrees TEXT NOT NULL DEFAULT '', degrees_bn TEXT NOT NULL DEFAULT '', reg_no TEXT NOT NULL DEFAULT '', about TEXT NOT NULL DEFAULT '', about_bn TEXT NOT NULL DEFAULT '', fee_new INTEGER NOT NULL DEFAULT 0, fee_follow INTEGER NOT NULL DEFAULT 0, follow_days INTEGER NOT NULL DEFAULT 30, fee_report INTEGER NOT NULL DEFAULT 0, active INTEGER NOT NULL DEFAULT 1, head_on INTEGER NOT NULL DEFAULT 1, head_left TEXT NOT NULL DEFAULT '', head_right TEXT NOT NULL DEFAULT '', foot TEXT NOT NULL DEFAULT '', m_top INTEGER NOT NULL DEFAULT 12, m_right INTEGER NOT NULL DEFAULT 12, m_bottom INTEGER NOT NULL DEFAULT 12, m_left INTEGER NOT NULL DEFAULT 12, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_doctors ON doctors(workspace_id,id);
CREATE UNIQUE INDEX IF NOT EXISTS ix_doctors_user ON doctors(workspace_id,user_id) WHERE user_id>0;
CREATE TABLE IF NOT EXISTS schedules(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL, chamber_id INTEGER NOT NULL, weekday INTEGER NOT NULL, start_min INTEGER NOT NULL, end_min INTEGER NOT NULL, max_patients INTEGER NOT NULL, minutes INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_schedules ON schedules(workspace_id,doctor_id);
CREATE TABLE IF NOT EXISTS holidays(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL DEFAULT 0, from_day TEXT NOT NULL, to_day TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sittings(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL, chamber_id INTEGER NOT NULL, schedule_id INTEGER NOT NULL DEFAULT 0, day TEXT NOT NULL, start_min INTEGER NOT NULL, end_min INTEGER NOT NULL, starts_at INTEGER NOT NULL, ends_at INTEGER NOT NULL, max_patients INTEGER NOT NULL, minutes INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'planned', started_at INTEGER NOT NULL DEFAULT 0, ended_at INTEGER NOT NULL DEFAULT 0, resume_at INTEGER NOT NULL DEFAULT 0, late_min INTEGER NOT NULL DEFAULT 0, notice TEXT NOT NULL DEFAULT '', last_serial INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(doctor_id,day,start_min));
CREATE INDEX IF NOT EXISTS ix_sittings ON sittings(workspace_id,day);
CREATE TABLE IF NOT EXISTS patients(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, name TEXT NOT NULL, phone TEXT NOT NULL DEFAULT '', email TEXT NOT NULL DEFAULT '', born INTEGER NOT NULL DEFAULT 0, sex TEXT NOT NULL DEFAULT '', address TEXT NOT NULL DEFAULT '', consent_at INTEGER NOT NULL DEFAULT 0, consent_by TEXT NOT NULL DEFAULT '', consent_text TEXT NOT NULL DEFAULT '', last_at INTEGER NOT NULL, erased_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_patients ON patients(workspace_id,phone);
CREATE TABLE IF NOT EXISTS bookings(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, sitting_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL, patient_id INTEGER NOT NULL, serial INTEGER NOT NULL, pos REAL NOT NULL, token TEXT NOT NULL UNIQUE, kind TEXT NOT NULL DEFAULT 'new', status TEXT NOT NULL DEFAULT 'booked', source TEXT NOT NULL, lang TEXT NOT NULL DEFAULT 'bn', priority INTEGER NOT NULL DEFAULT 0, priority_reason TEXT NOT NULL DEFAULT '', reason TEXT NOT NULL DEFAULT '', cancelled_by TEXT NOT NULL DEFAULT '', moved INTEGER NOT NULL DEFAULT 0, arrived_at INTEGER NOT NULL DEFAULT 0, called_at INTEGER NOT NULL DEFAULT 0, calls INTEGER NOT NULL DEFAULT 0, in_at INTEGER NOT NULL DEFAULT 0, out_at INTEGER NOT NULL DEFAULT 0, created_by INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(sitting_id,serial));
CREATE UNIQUE INDEX IF NOT EXISTS ix_bookings_once ON bookings(sitting_id,patient_id) WHERE status<>'cancelled';
CREATE INDEX IF NOT EXISTS ix_bookings_patient ON bookings(workspace_id,patient_id);
CREATE UNIQUE INDEX IF NOT EXISTS ix_bookings_room ON bookings(sitting_id) WHERE status='in_room';
CREATE UNIQUE INDEX IF NOT EXISTS ix_bookings_called ON bookings(sitting_id) WHERE status='called';
CREATE TABLE IF NOT EXISTS payments(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, booking_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL, receipt_no INTEGER NOT NULL, type TEXT NOT NULL, kind TEXT NOT NULL, fee INTEGER NOT NULL, discount INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '', amount INTEGER NOT NULL, method TEXT NOT NULL, taken_by INTEGER NOT NULL, day TEXT NOT NULL, closing_id INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL, UNIQUE(booking_id,type), UNIQUE(workspace_id,receipt_no));
CREATE INDEX IF NOT EXISTS ix_payments ON payments(workspace_id,day);
CREATE TABLE IF NOT EXISTS closings(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, day TEXT NOT NULL, receipts INTEGER NOT NULL, total INTEGER NOT NULL, cash INTEGER NOT NULL, other INTEGER NOT NULL, counted INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '', closed_by INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS visits(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, booking_id INTEGER NOT NULL UNIQUE, doctor_id INTEGER NOT NULL, patient_id INTEGER NOT NULL, bp TEXT NOT NULL DEFAULT '', pulse TEXT NOT NULL DEFAULT '', temp TEXT NOT NULL DEFAULT '', weight TEXT NOT NULL DEFAULT '', spo2 TEXT NOT NULL DEFAULT '', complaint TEXT NOT NULL DEFAULT '', findings TEXT NOT NULL DEFAULT '', diagnosis TEXT NOT NULL DEFAULT '', notes TEXT NOT NULL DEFAULT '', tests TEXT NOT NULL DEFAULT '', advice TEXT NOT NULL DEFAULT '', follow_day TEXT NOT NULL DEFAULT '', updated_at INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_visits ON visits(workspace_id,patient_id);
CREATE TABLE IF NOT EXISTS rx(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, visit_id INTEGER NOT NULL, medicine TEXT NOT NULL, dose TEXT NOT NULL DEFAULT '', timing TEXT NOT NULL DEFAULT '', days TEXT NOT NULL DEFAULT '');
CREATE INDEX IF NOT EXISTS ix_rx ON rx(visit_id);
CREATE TABLE IF NOT EXISTS pads(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL, kind TEXT NOT NULL, body TEXT NOT NULL, dose TEXT NOT NULL DEFAULT '', timing TEXT NOT NULL DEFAULT '', days TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_pads ON pads(workspace_id,doctor_id);
CREATE TABLE IF NOT EXISTS messages(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, booking_id INTEGER NOT NULL, patient_id INTEGER NOT NULL, doctor_id INTEGER NOT NULL, dedupe TEXT NOT NULL UNIQUE, kind TEXT NOT NULL, channel TEXT NOT NULL, address TEXT NOT NULL, body TEXT NOT NULL, status TEXT NOT NULL, tries INTEGER NOT NULL DEFAULT 0, next_at INTEGER NOT NULL DEFAULT 0, error TEXT NOT NULL DEFAULT '', sent_at INTEGER NOT NULL DEFAULT 0, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_messages ON messages(workspace_id,status);
CREATE TABLE IF NOT EXISTS opened(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, patient_id INTEGER NOT NULL, user_id INTEGER NOT NULL, what TEXT NOT NULL, ip TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_opened ON opened(workspace_id,patient_id);
`

const (
	consentEn = "I agree that this clinic keeps my name, phone number, age and visit record to run my appointment and treatment. I can ask for a copy or for removal at any time."
	consentBn = "আমার নাম, মোবাইল নম্বর, বয়স ও ভিজিটের তথ্য সিরিয়াল ও চিকিৎসার প্রয়োজনে এই ক্লিনিক সংরক্ষণ করবে, এতে আমি সম্মত। আমি যেকোনো সময় তথ্যের কপি চাইতে বা তা মুছে ফেলতে বলতে পারব।"
)

// specialities a doctor can be listed under.
var specialities = []string{"Medicine", "Child health", "Gynaecology and obstetrics", "Heart", "Skin", "Bone and joint", "Ear, nose and throat", "Eye", "Dental", "Diabetes and hormone", "Mental health", "Stomach and liver", "Kidney", "Nerve and brain", "Surgery", "Physiotherapy", "General practice"}

// Setup creates the tables, routes and background work.
func Setup(x context.Context, a *platform.App) error {
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	s := &service{a}
	if err := a.AddResource(&platform.Resource{
		Key: "chambers", Title: "Chambers", Singular: "chamber", Icon: "home", Write: "owner", Read: "editor", Order: "name", Limit: "chambers",
		Desc: "Rooms or addresses where doctors sit. Patients search by area.",
		Fields: []platform.Field{
			{Name: "name", Label: "Chamber", Type: "text", Required: true, List: true, Help: "For example Room 2, or the name of the building."},
			{Name: "name_bn", Label: "Chamber in Bangla", Type: "text"},
			{Name: "area", Label: "Area", Type: "text", Required: true, List: true, Help: "Patients search by this, for example Mirpur."},
			{Name: "area_bn", Label: "Area in Bangla", Type: "text"},
			{Name: "address", Label: "Address", Type: "text", List: true},
			{Name: "address_bn", Label: "Address in Bangla", Type: "text"},
			{Name: "phone", Label: "Serial phone", Type: "text", List: true},
		},
		Saved: func(c *ctx, _ int64, _ bool) { s.poke(c.WSID(), 0) },
	}); err != nil {
		return err
	}
	s.guardChambers()
	a.Starter = func(ws, _ int64) error { _, err := s.clinic(ws); return err }
	a.Addresses = s.addresses
	a.Dashboard = s.dashboard
	s.publicRoutes()
	s.setupRoutes()
	s.deskRoutes()
	s.patientRoutes()
	s.roomRoutes()
	s.moneyRoutes()
	s.messageRoutes()
	s.apiRoutes()
	a.Every(x, 10*time.Second, s.deliver)
	a.Every(x, 5*time.Minute, func(context.Context) { s.remind() })
	a.Every(x, time.Hour, func(context.Context) { s.daily() })
	s.daily()
	return nil
}

// daily opens the next weeks, closes forgotten sessions and removes old records.
func (s *service) daily() {
	cs, _ := s.a.DB.All("SELECT workspace_id FROM clinics")
	for _, c := range cs {
		_ = s.plan(c.I("workspace_id"))
		_ = s.closeOld(c.I("workspace_id"))
		_ = s.forgetOld(c.I("workspace_id"))
	}
}

// clinic returns the settings of a workspace and creates them the first time.
func (s *service) clinic(ws int64) (Row, error) {
	c, err := s.a.DB.One("SELECT c.*,w.name,w.status AS ws_status FROM clinics c JOIN workspaces w ON w.id=c.workspace_id WHERE workspace_id=?", ws)
	if err != nil || c != nil {
		return c, err
	}
	name, _ := s.a.DB.One("SELECT name FROM workspaces WHERE id=?", ws)
	if name == nil {
		return nil, platform.ErrNotFound
	}
	if _, err = s.a.DB.Run("INSERT INTO clinics(workspace_id,slug,tv_token,consent,consent_bn,created_at) VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING", ws, slugOf(name.S("name"))+"-"+platform.Token(2), platform.Token(16), consentEn, consentBn, platform.Now()); err != nil {
		return nil, err
	}
	return s.a.DB.One("SELECT c.*,w.name,w.status AS ws_status FROM clinics c JOIN workspaces w ON w.id=c.workspace_id WHERE workspace_id=?", ws)
}

func slugOf(s string) string {
	out := []rune{}
	for _, r := range strings.ToLower(s) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			out = append(out, r)
		} else if len(out) > 0 && out[len(out)-1] != '-' {
			out = append(out, '-')
		}
	}
	if v := strings.Trim(string(out[:min(len(out), 40)]), "-"); v != "" {
		return v
	}
	return "clinic"
}

func (s *service) addresses() []string {
	out := []string{"/find"}
	rs, _ := s.a.DB.All("SELECT c.slug,d.id FROM clinics c JOIN workspaces w ON w.id=c.workspace_id AND w.status='active' JOIN doctors d ON d.workspace_id=c.workspace_id AND d.active=1 WHERE c.public=1 ORDER BY c.slug,d.id")
	last := ""
	for _, r := range rs {
		if r.S("slug") != last {
			last = r.S("slug")
			out = append(out, "/c/"+last)
		}
		out = append(out, "/c/"+last+"/"+r.S("id"))
	}
	return out
}

// poke tells every open screen that a session changed. The event carries no personal data.
func (s *service) poke(ws, sitting int64) {
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), "queue", Row{"sitting": sitting})
	s.a.Hub.Publish(fmt.Sprintf("tv:%d", ws), "queue", Row{})
	if sitting > 0 {
		s.a.Hub.Publish(fmt.Sprintf("sit:%d", sitting), "queue", Row{})
	}
}

// eye is what the signed-in person may work with.
type eye struct {
	WS, UID, Doctor int64 // Doctor is the linked profile, 0 when there is none
	Role            string
}

func (s *service) eye(c *ctx) eye {
	e := eye{WS: c.WSID(), UID: c.UID(), Role: c.Role}
	if c.Role == "manager" || c.Role == "owner" {
		e.Doctor = s.a.DB.Int("SELECT id FROM doctors WHERE workspace_id=? AND user_id=?", e.WS, e.UID)
	}
	return e
}

// desk reports whether the person may work with bookings of a doctor.
func (e eye) desk(doctor int64) bool {
	return e.Role == "owner" || e.Role == "editor" || (e.Role == "manager" && e.Doctor > 0 && e.Doctor == doctor)
}

// notes reports whether the person may read the clinical notes of a doctor.
func (e eye) notes(doctor int64) bool {
	return e.Role == "owner" || (e.Role == "manager" && e.Doctor > 0 && e.Doctor == doctor)
}

// only is a condition that limits a query to the doctors a person may see.
func (e eye) only(col string) string {
	switch e.Role {
	case "owner", "editor":
		return "1=1"
	case "manager":
		return col + "=" + strconv.FormatInt(e.Doctor, 10)
	}
	return "1=0"
}

// roles limits a route to a list of roles. The rank alone cannot say it: reception may
// take bookings but not read notes, and accounts see money only.
func roles(list string, h platform.Handler) platform.Handler {
	return func(c *ctx) error {
		if !slices.Contains(strings.Split(list, ","), c.Role) {
			return platform.ErrForbidden
		}
		return h(c)
	}
}

const (
	desk    = "owner,manager,editor"
	counter = "owner,editor"
	medical = "owner,manager"
)

func bad(c *ctx, s string, args ...any) error { return platform.UserError(say(c.Lang, s, args...)) }

// trouble is a refusal with values. It is translated when it reaches a person.
type trouble struct {
	text string
	args []any
}

func (t trouble) Error() string { return say("en", t.text, slices.Clone(t.args)...) }

func no(text string, args ...any) error { return trouble{text, args} }

// speak turns a refusal into the language of the reader.
func speak(c *ctx, err error) error {
	if t, ok := err.(trouble); ok {
		return platform.UserError(say(c.Lang, t.text, slices.Clone(t.args)...))
	}
	return err
}

func atoi(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(toASCII.Replace(s)), 10, 64)
	return n
}

// phone brings a Bangladeshi mobile number into the form 01XXXXXXXXX.
func phone(s string) (string, bool) {
	d := ""
	for _, r := range toASCII.Replace(s) {
		if r >= '0' && r <= '9' {
			d += string(r)
		}
	}
	d = strings.TrimPrefix(strings.TrimPrefix(d, "00"), "88")
	return d, len(d) == 11 && d[0] == '0' && d[1] == '1' && d[2] >= '3'
}

// born stores the year of birth, so that the age stays right in later years.
func born(age string) int64 {
	if n := atoi(age); strings.TrimSpace(age) != "" && n >= 0 && n < 125 {
		return int64(at(platform.Now()).Year()) - n
	}
	return 0
}

func ageOf(r Row) string {
	if r.I("born") == 0 {
		return ""
	}
	return strconv.Itoa(at(platform.Now()).Year() - int(r.I("born")))
}

func parseMinute(s string) (int64, bool) {
	t, err := time.Parse("15:04", s)
	return int64(t.Hour()*60 + t.Minute()), err == nil
}

func money(s string) (int64, bool) {
	s = strings.ReplaceAll(toASCII.Replace(strings.TrimSpace(s)), ",", "")
	if s == "" {
		return 0, true
	}
	x, err := strconv.ParseFloat(s, 64)
	if err != nil || !(x >= 0 && x <= 1e7) {
		return 0, false
	}
	return int64(x*100 + 0.5), true
}

func validDay(d string) bool { _, err := time.Parse("2006-01-02", d); return err == nil }

const sittingCols = "s.*,d.name AS doctor,d.name_bn AS doctor_bn,d.speciality,d.user_id AS doctor_user,h.name AS chamber,h.name_bn AS chamber_bn,h.area,h.area_bn,h.address,h.address_bn,h.phone AS chamber_phone"
const sittingFrom = " FROM sittings s JOIN doctors d ON d.id=s.doctor_id JOIN chambers h ON h.id=s.chamber_id "

func (s *service) sitting(db reader, ws, id int64) (Row, error) {
	r, err := db.One("SELECT "+sittingCols+sittingFrom+"WHERE s.id=? AND s.workspace_id=?", id, ws)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

// mine loads a session that the person may work with.
func (s *service) mine(c *ctx, id int64) (Row, eye, error) {
	e := s.eye(c)
	r, err := s.sitting(s.a.DB, e.WS, id)
	if err == nil && !e.desk(r.I("doctor_id")) {
		err = platform.ErrNotFound
	}
	return r, e, err
}
