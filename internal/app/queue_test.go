package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

func (s *service) take(t *testing.T, ws, sitting int64, n int, here bool) Row {
	t.Helper()
	b, err := s.book(ws, want{Sitting: sitting, Name: fmt.Sprint("Patient ", n), Phone: fmt.Sprintf("01700000%03d", n), Source: "phone", Arrived: here})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (s *service) must(t *testing.T, ws int64, b Row, do string) {
	t.Helper()
	if _, err := s.step(ws, b.I("id"), do, "reason"); err != nil {
		t.Fatalf("%s serial %d: %v", do, b.I("serial"), err)
	}
}

func TestPaceFollowsTheSession(t *testing.T) {
	near := func(a, b float64) bool { return math.Abs(a-b) < 0.01 }
	for _, c := range []struct {
		planned float64
		real    []float64
		want    float64
	}{
		{10, nil, 10},
		{10, []float64{14}, 11}, // one slow visit moves the time only a little
		{10, []float64{14, 14, 14, 14, 14, 14, 14, 14}, 12.909}, // eight of them decide
		{10, []float64{90}, 17.5},                               // a forgotten click counts as four visits
		{10, []float64{0.1}, 8.125},
		{10, []float64{99, 99, 10, 10, 10, 10, 10, 10, 10, 10}, 10}, // only the last eight count
	} {
		if got := paceOf(c.planned, c.real); !near(got, c.want) {
			t.Errorf("paceOf(%v,%v)=%v, want %v", c.planned, c.real, got, c.want)
		}
	}
}

func TestForecast(t *testing.T) {
	const now = 1_000_000
	q := []Row{
		{"id": int64(1), "status": "in_room", "kind": "new", "called_at": int64(now - 240)},
		{"id": int64(2), "status": "arrived", "kind": "report"},
		{"id": int64(3), "status": "booked", "kind": "new"},
		{"id": int64(4), "status": "arrived", "kind": "new"},
	}
	running := Row{"starts_at": int64(now - 3600), "started_at": int64(now - 3000)}
	at := func(m map[int64]place) (o []int64) {
		for i := range int64(4) {
			o = append(o, (m[i+1].At-now)/60)
		}
		return
	}
	// 6 minutes are left in the room, a report takes 5, somebody absent counts half
	if got := at(forecast(running, q, 10, now)); !slices.Equal(got, []int64{0, 6, 11, 16}) {
		t.Errorf("running session: %v", got)
	}
	// a break moves everybody
	if got := at(forecast(Row{"starts_at": int64(0), "started_at": int64(now - 3000), "resume_at": int64(now + 900)}, q[1:], 10, now)); !slices.Equal(got[1:], []int64{15, 20, 25}) {
		t.Errorf("break: %v", got)
	}
	// before the start everybody counts in full, and a delay replaces the start
	late := Row{"starts_at": int64(now + 1800), "resume_at": int64(now + 3600)}
	m := forecast(late, q[1:], 10, now)
	if got := at(m); !slices.Equal(got[1:], []int64{60, 65, 75}) || m[4].Ahead != 2 {
		t.Errorf("late start: %v %v", got, m[4])
	}
	// a visit that takes longer than usual still leaves a minute
	q[0]["called_at"] = int64(now - 9000)
	if got := at(forecast(running, q, 10, now)); got[1] != 1 {
		t.Errorf("long visit: %v", got)
	}
}

func TestFees(t *testing.T) {
	d := Row{"fee_new": int64(800), "fee_follow": int64(500), "follow_days": int64(30), "fee_report": int64(100)}
	for _, c := range []struct {
		kind, last, day string
		want            int64
	}{{"new", "2027-01-01", "2027-01-02", 800}, {"follow", "2027-01-01", "2027-01-31", 500}, {"follow", "2027-01-01", "2027-02-01", 800}, {"follow", "", "2027-02-01", 800}, {"report", "", "2027-02-01", 100}} {
		if got := feeOf(d, c.kind, c.last, c.day); got != c.want {
			t.Errorf("%v: %d", c, got)
		}
	}
}

func TestSerialsAreUniqueUnderLoad(t *testing.T) {
	s, ws, id := clinicFor(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	got, full := []int64{}, 0
	for i := range 70 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b, err := s.book(ws, want{Sitting: id["sitting"], Name: fmt.Sprint("P", i), Phone: fmt.Sprintf("017000%05d", i), Source: []string{"online", "phone"}[i%2]})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				got = append(got, b.I("serial"))
			} else if strings.Contains(err.Error(), "full") {
				full++
			} else {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	slices.Sort(got)
	if len(got) != 30 || full != 40 || got[0] != 1 || got[29] != 30 || len(slices.Compact(got)) != 30 {
		t.Fatalf("%d serials, %d refused: %v", len(got), full, got)
	}
	if n := s.a.Used(ws, "serials"); n != 30 {
		t.Errorf("refused bookings were counted: %d", n)
	}
	// moving into a full session is refused, too
	b := s.take(t, ws, id["later"], 900, false)
	if _, err := s.move(ws, b.I("id"), id["sitting"], false); err == nil {
		t.Error("moved into a full session")
	}
}

func TestOnePatientOneSerial(t *testing.T) {
	s, ws, id := clinicFor(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := []string{"Rahima  Begum", " rahima begum"}[i%2]
			if _, err := s.book(ws, want{Sitting: id["sitting"], Name: name, Phone: "01700000001", Source: "online"}); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 || s.a.DB.Int("SELECT COUNT(*) FROM patients") != 1 {
		t.Fatalf("%d serials, %d patients", ok, s.a.DB.Int("SELECT COUNT(*) FROM patients"))
	}
	// the family can book under the same number, up to four online
	for i, want4 := range []bool{true, true, true, false} {
		_, err := s.book(ws, want{Sitting: id["sitting"], Name: fmt.Sprint("Child ", i), Phone: "01700000001", Source: "online"})
		if (err == nil) != want4 {
			t.Errorf("family member %d: %v", i, err)
		}
	}
	// a stranger cannot add an email to a stored patient
	if _, err := s.book(ws, want{Sitting: id["later"], Name: "Rahima Begum", Phone: "01700000001", Email: "stranger@x.test", Source: "online"}); err != nil {
		t.Fatal(err)
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM patients WHERE email<>''") != 0 {
		t.Error("the stored record was changed from the public page")
	}
}

func TestQueueOrder(t *testing.T) {
	s, ws, id := clinicFor(t)
	b := map[int]Row{}
	for i := 1; i <= 7; i++ {
		b[i] = s.take(t, ws, id["sitting"], i, false)
	}
	for _, i := range []int{5, 3, 2, 4} { // the order of arrival does not matter
		s.must(t, ws, b[i], "arrive")
	}
	// many hands on the button call one patient
	var wg sync.WaitGroup
	for range 15 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.next(ws, id["sitting"]) }()
	}
	wg.Wait()
	called, _ := s.a.DB.All("SELECT serial FROM bookings WHERE status='called'")
	if len(called) != 1 || called[0].I("serial") != 2 {
		t.Fatal("called", called)
	}
	s.must(t, ws, b[2], "skip")
	s.must(t, ws, b[2], "return") // behind the next two: 3 4 2 5
	s.must(t, ws, b[6], "arrive")
	s.must(t, ws, b[6], "priority") // before everybody
	order := func() (out []int64) {
		q, _, err := outlook(s.a.DB, Row{"id": id["sitting"], "minutes": int64(10)})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range q {
			if r.S("status") != "booked" {
				out = append(out, r.I("serial"))
			}
		}
		return
	}
	if got := order(); !slices.Equal(got, []int64{6, 3, 4, 2, 5}) {
		t.Fatal(got)
	}
	n, err := s.next(ws, id["sitting"])
	if err != nil || n.I("serial") != 6 {
		t.Fatal(n, err)
	}
	s.must(t, ws, b[6], "in")
	if _, err := s.step(ws, b[3].I("id"), "in", ""); err == nil {
		t.Error("two patients in one room")
	}
	s.must(t, ws, b[6], "done")
	s.must(t, ws, b[3], "in")
	s.must(t, ws, b[3], "done")
	s.must(t, ws, b[1], "arrive") // late: 3 has been seen, so behind 4 and 2
	if got := order(); !slices.Equal(got, []int64{4, 2, 1, 5}) {
		t.Fatal(got)
	}
	if err := s.end(ws, id["sitting"]); err == nil {
		t.Error("the session ended while people wait")
	}
	for _, i := range []int{4, 2, 1, 5} {
		s.must(t, ws, b[i], "cancel")
	}
	if err := s.end(ws, id["sitting"]); err != nil {
		t.Fatal(err)
	}
	if got := s.a.DB.Int("SELECT COUNT(*) FROM bookings WHERE status='no_show'"); got != 1 {
		t.Error("no-shows", got)
	}
}

func TestMoneyUnderLoad(t *testing.T) {
	s, ws, id := clinicFor(t)
	bs := []Row{}
	for i := range 12 {
		bs = append(bs, s.take(t, ws, id["sitting"], i, true))
	}
	var wg sync.WaitGroup
	for _, b := range bs {
		for range 4 {
			wg.Add(1)
			go func() { defer wg.Done(); _, _ = s.pay(ws, 1, b, "new", "", "cash", 0) }()
		}
	}
	wg.Wait()
	if n, sum, nr := s.a.DB.Int("SELECT COUNT(*) FROM payments"), s.a.DB.Int("SELECT SUM(amount) FROM payments"), s.a.DB.Int("SELECT MAX(receipt_no) FROM payments"); n != 12 || sum != 12*80000 || nr != 12 {
		t.Fatalf("%d receipts, %d poisha, last number %d", n, sum, nr)
	}
	first := s.a.DB.Int("SELECT id FROM payments ORDER BY id LIMIT 1")
	for range 5 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.refund(ws, 1, first, "wrong patient") }()
	}
	wg.Wait()
	if sum := s.a.DB.Int("SELECT SUM(amount) FROM payments"); sum != 11*80000 {
		t.Fatal("after one refund", sum)
	}
	if _, err := s.closeCash(ws, 1, 100, ""); err == nil {
		t.Error("a difference without a note was accepted")
	}
	for range 6 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = s.closeCash(ws, 1, 11*80000, "") }()
	}
	wg.Wait()
	if c, _ := s.a.DB.All("SELECT * FROM closings"); len(c) != 1 || c[0].I("total") != 11*80000 || c[0].I("receipts") != 13 {
		t.Fatal(c)
	}
	// discounts
	b := s.take(t, ws, id["sitting"], 50, true)
	for _, c := range []struct {
		off int64
		why string
	}{{90000, "x"}, {-1, "x"}, {1000, " "}} {
		if _, err := s.pay(ws, 1, b, "new", c.why, "cash", c.off); err == nil {
			t.Errorf("discount %v was accepted", c)
		}
	}
	if _, err := s.pay(ws, 1, b, "follow", "neighbour", "bkash", 5000); err != nil {
		t.Fatal(err)
	}
	// nobody was here before, so the follow-up fee does not apply
	if n := s.a.DB.Int("SELECT amount FROM payments WHERE booking_id=?", b.I("id")); n != 75000 {
		t.Error("follow-up without an earlier visit costs", n)
	}
}

func TestPlanAndHolidays(t *testing.T) {
	s, ws, id := clinicFor(t)
	wd := int64(at(platform.Now()).Weekday()+3) % 7
	put(t, s, "schedules", Row{"workspace_id": ws, "doctor_id": id["doctor"], "chamber_id": id["chamber"], "weekday": wd, "start_min": 600, "end_min": 700, "max_patients": 5, "minutes": 10})
	for range 3 {
		if err := s.plan(ws); err != nil {
			t.Fatal(err)
		}
	}
	if n := s.a.DB.Int("SELECT COUNT(*) FROM sittings WHERE start_min=600"); n != 3 {
		t.Fatalf("%d sessions in three weeks", n)
	}
	r, _ := s.a.DB.One("SELECT * FROM sittings WHERE start_min=600 ORDER BY day")
	b := s.take(t, ws, r.I("id"), 1, false)
	if err := s.a.DB.Tx(func(x *tx) error { _, err := cancelSitting(x, ws, r.I("id"), "ill"); return err }); err != nil {
		t.Fatal(err)
	}
	if n := s.tellClinicCancelled(r.I("id")); n != 1 {
		t.Error("told", n)
	}
	s.tellClinicCancelled(r.I("id"))
	if n := s.a.DB.Int("SELECT COUNT(*) FROM messages WHERE kind='cancelled'"); n != 1 {
		t.Error("messages", n)
	}
	n, err := s.move(ws, b.I("id"), id["later"], false)
	if err != nil || n.S("status") != "booked" || n.S("token") != b.S("token") {
		t.Error("a patient of a cancelled session cannot choose another one", n, err)
	}
	if _, err := s.move(ws, b.I("id"), id["elsewhere"], false); err == nil {
		t.Error("moved to another doctor")
	}
}

func TestGateway(t *testing.T) {
	s, ws, id := clinicFor(t)
	var mu sync.Mutex
	bodies, fail := []string{}, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		h := hmac.New(sha256.New, []byte("s3"))
		h.Write(b)
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("X-Signature") != "sha256="+hex.EncodeToString(h.Sum(nil)) {
			t.Error("signature")
		}
		if fail {
			fail = false
			http.Error(w, "busy", 503)
			return
		}
		bodies = append(bodies, string(b))
	}))
	defer srv.Close()
	if _, err := s.a.DB.Run("UPDATE clinics SET sms_on=1,sms_url=?,sms_secret=? WHERE workspace_id=?", srv.URL, s.a.Seal("s3"), ws); err != nil {
		t.Fatal(err)
	}
	b := s.take(t, ws, id["later"], 7, false)
	s.tell(b.I("id"), "booked")
	s.tell(b.I("id"), "booked")
	s.deliver(context.Background()) // private addresses are refused by default
	if m, _ := s.a.DB.One("SELECT * FROM messages"); m.S("status") != "queued" || !strings.Contains(m.S("error"), "private") {
		t.Fatal(m)
	}
	s.a.Cfg.AllowPrivateNet = true
	for range 3 {
		_, _ = s.a.DB.Run("UPDATE messages SET next_at=0")
		s.deliver(context.Background())
	}
	m, _ := s.a.DB.All("SELECT * FROM messages")
	if len(m) != 1 || m[0].S("status") != "sent" || m[0].I("tries") != 3 || len(bodies) != 1 || !strings.Contains(bodies[0], "+8801700000007") || !strings.Contains(bodies[0], "/q/"+b.S("token")) {
		t.Fatal(m, bodies)
	}
}

func TestEraseAndRetention(t *testing.T) {
	s, ws, id := clinicFor(t)
	b := s.take(t, ws, id["sitting"], 1, true)
	if _, err := s.pay(ws, 1, b, "new", "cousin of Patient 1", "cash", 100); err != nil {
		t.Fatal(err)
	}
	s.must(t, ws, b, "in")
	s.must(t, ws, b, "done")
	v := put(t, s, "visits", Row{"workspace_id": ws, "booking_id": b.I("id"), "doctor_id": id["doctor"], "patient_id": b.I("patient_id"), "complaint": "secret", "updated_at": 1})
	if _, err := s.a.DB.Insert("rx", Row{"workspace_id": ws, "visit_id": v, "medicine": "secret"}); err != nil {
		t.Fatal(err)
	}
	s.tell(b.I("id"), "booked")
	if _, err := s.a.DB.Run("UPDATE patients SET last_at=?", platform.Now()-400*86400); err != nil {
		t.Fatal(err)
	}
	if _, err := s.a.DB.Run("UPDATE clinics SET retention_months=12"); err != nil {
		t.Fatal(err)
	}
	if err := s.forgetOld(ws); err != nil || s.a.DB.Int("SELECT COUNT(*) FROM visits") != 1 {
		t.Fatal("a patient with a session today was erased", err)
	}
	if _, err := s.a.DB.Run("UPDATE sittings SET day='2020-01-01' WHERE id=?", id["sitting"]); err != nil {
		t.Fatal(err)
	}
	if err := s.forgetOld(ws); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"SELECT COUNT(*) FROM visits", "SELECT COUNT(*) FROM rx", "SELECT COUNT(*) FROM messages", "SELECT COUNT(*) FROM patients WHERE name<>'' OR phone<>''", "SELECT COUNT(*) FROM payments WHERE reason<>''", "SELECT COUNT(*) FROM bookings WHERE token='" + b.S("token") + "'"} {
		if n := s.a.DB.Int(q); n != 0 {
			t.Errorf("%s: %d", q, n)
		}
	}
	if s.a.DB.Int("SELECT SUM(amount) FROM payments") != 79900 {
		t.Error("the money of an erased patient is missing in the books")
	}
}
