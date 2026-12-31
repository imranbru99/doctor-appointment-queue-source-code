package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

type browser struct {
	t *testing.T
	h http.Handler
	s *service
}

// go_ sends a request as a user, 0 for a visitor.
func (b browser) send(uid int64, method, path string, form url.Values) *httptest.ResponseRecorder {
	b.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	if method == "POST" {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if uid > 0 {
		tok := fmt.Sprint("session", uid)
		_, _ = b.s.a.DB.Run("INSERT OR IGNORE INTO sessions(token,user_id,agent,ip,created_at,expires_at) VALUES(?,?,'x','x',?,?)", platform.Hash(tok), uid, platform.Now(), platform.Now()+9999)
		r.AddCookie(&http.Cookie{Name: "sid", Value: tok})
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, r)
	if w.Code == 500 {
		b.t.Errorf("%s %s answered 500", method, path)
	}
	return w
}

func said(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == "flash" {
			v, _ := url.QueryUnescape(c.Value)
			return v
		}
	}
	return ""
}

func TestRolesPagesAndStates(t *testing.T) {
	s, ws, id := clinicFor(t)
	b := browser{t, s.a.Handler(), s}
	// one serial in every state
	st := map[string]Row{}
	names := []string{"booked", "arrived", "skipped", "no_show", "cancelled", "done", "in_room", "called"}
	for i, n := range names {
		st[n] = s.take(t, ws, id["sitting"], i+1, false)
	}
	steps := map[string][]string{"arrived": {"arrive"}, "skipped": {"arrive", "skip"}, "no_show": {"no_show"}, "cancelled": {"cancel"}, "done": {"arrive", "in", "done"}, "in_room": {"arrive", "in"}}
	for _, n := range names {
		for _, do := range steps[n] {
			s.must(t, ws, st[n], do)
		}
	}
	s.must(t, ws, st["called"], "arrive")
	if _, err := s.step(ws, st["called"].I("id"), "priority", "Elderly"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.next(ws, id["sitting"]); err != nil || n.I("id") != st["called"].I("id") {
		t.Fatal(n, err)
	}
	pid, err := s.pay(ws, id["editor"], st["done"], "new", "test", "cash", 5000)
	if err != nil {
		t.Fatal(err)
	}
	s.tell(st["booked"].I("id"), "booked")
	cl, _ := s.clinic(ws)
	done, room := st["done"].S("id"), st["in_room"].S("id")
	if w := b.send(id["manager"], "POST", "/app/visit/"+room, url.Values{"complaint": {"PRIVATE-WORD"}, "medicine": {"Tab. X", "", "Tab. Y"}, "dose": {"1+0+1", "", "0+0+1"}, "do": {"save"}}); w.Code != 303 {
		t.Fatal(w.Code)
	}
	put(t, s, "pads", Row{"workspace_id": ws, "doctor_id": id["doctor"], "kind": "advice", "body": "পানি"})
	// who may open what: o owner, m doctor, e reception, v accounts
	pages := map[string]string{
		"/app": "omev", "/app/queue/" + fmt.Sprint(id["sitting"]): "ome", "/app/queue/" + fmt.Sprint(id["later"]): "ome", "/app/queue/" + fmt.Sprint(id["elsewhere"]): "oe",
		"/app/queue/" + fmt.Sprint(id["sitting"]) + "?phone=01700000001": "ome", "/app/sittings": "ome", "/app/patients": "ome", "/app/patients/" + st["done"].S("patient_id"): "ome",
		"/app/patients/" + st["done"].S("patient_id") + "/export.json": "o", "/app/visit/" + room: "om", "/app/visit/" + room + "/print": "om", "/app/visit/" + done: "om",
		"/app/room": "om", "/app/pad": "om", "/app/messages": "ome", "/app/messages?show=all": "ome", "/app/cash": "oe", "/app/receipts/" + fmt.Sprint(pid): "ome", "/app/reports": "omev",
		"/app/reports/income.csv": "omv", "/app/reports/sessions.csv": "ome", "/app/reports/closings.csv": "oev", "/app/doctors": "ome", "/app/doctors/" + fmt.Sprint(id["doctor"]): "ome", "/app/doctors/new": "o",
		"/app/clinic": "o", "/app/chambers": "ome", "/app/chambers/" + fmt.Sprint(id["chamber"]): "ome", "/app/chambers/export.csv": "ome", "/app/chambers/new": "o", "/app/team": "omev", "/app/billing": "o", "/app/api-keys": "o", "/app/settings": "omev", "/app/tickets": "omev", "/app/notifications": "omev", "/app/activity": "o",
	}
	for _, n := range names {
		if n != "cancelled" {
			pages["/app/bookings/"+st[n].S("id")+"/slip"] = "ome"
		}
	}
	for _, lang := range []string{"en", "bn"} {
		if _, err := s.a.DB.Run("UPDATE users SET lang=?", lang); err != nil {
			t.Fatal(err)
		}
		for p, who := range pages {
			for role, k := range map[string]string{"owner": "o", "manager": "m", "editor": "e", "viewer": "v"} {
				w := b.send(id[role], "GET", p, nil)
				if ok := w.Code == 200; ok != strings.Contains(who, k) {
					t.Errorf("%s opened %s: %d", role, p, w.Code)
				}
				if (role == "editor" || role == "viewer") && strings.Contains(w.Body.String(), "PRIVATE-WORD") {
					t.Errorf("%s sees clinical notes on %s", role, p)
				}
				if role == "viewer" && strings.Contains(w.Body.String(), "Patient ") {
					t.Errorf("accounts see a patient on %s", p)
				}
			}
			if w := b.send(0, "GET", p, nil); w.Code != 303 {
				t.Errorf("a visitor got %d on %s", w.Code, p)
			}
		}
	}
	// public pages in both languages, and the private link in every state
	public := []string{"/", "/find", "/find?q=one&speciality=Medicine&area=Mirpur", "/c/" + cl.S("slug"), fmt.Sprintf("/c/%s/%d", cl.S("slug"), id["doctor"]), "/tv/" + cl.S("tv_token"), "/tv/" + cl.S("tv_token") + "?l=en", "/register", "/login", "/forgot", "/features", "/pricing", "/faq", "/about", "/privacy", "/terms", "/docs", "/contact", "/status", "/blog", "/sitemap.xml"}
	for _, n := range names {
		public = append(public, "/q/"+st[n].S("token"))
	}
	for _, state := range []string{"open", "paused", "ended", "planned", "cancelled"} {
		if _, err := s.a.DB.Run("UPDATE sittings SET status=?,late_min=30,resume_at=?,notice='n' WHERE id=?", state, platform.Now()+600, id["sitting"]); err != nil {
			t.Fatal(err)
		}
		for _, p := range public {
			w := b.send(0, "GET", p, nil)
			if w.Code != 200 {
				t.Errorf("%s with a session %s: %d", p, state, w.Code)
			}
			if strings.HasPrefix(p, "/tv/") && strings.Contains(w.Body.String(), "Patient ") {
				t.Error("the waiting room screen shows a name")
			}
		}
		for _, p := range []string{"/app", "/app/room", fmt.Sprintf("/app/room?sitting=%d", id["sitting"]), fmt.Sprintf("/app/queue/%d", id["sitting"]), "/app/sittings"} {
			if w := b.send(id["manager"], "GET", p, nil); w.Code != 200 {
				t.Errorf("%s with a session %s: %d", p, state, w.Code)
			}
		}
	}
	if s.a.DB.Int("SELECT COUNT(*) FROM opened WHERE user_id=? AND what='visit'", id["owner"]) == 0 {
		t.Error("opening notes was not logged")
	}
}

func TestWritesAreGuarded(t *testing.T) {
	s, ws, id := clinicFor(t)
	b := browser{t, s.a.Handler(), s}
	other := s.take(t, ws, id["elsewhere"], 1, true)
	mine := s.take(t, ws, id["sitting"], 2, true)
	stranger, _ := s.a.CreateUser("Stranger", "stranger@x.test", "a-long-password", "user")
	if _, err := s.a.CreateWorkspace("Else", stranger); err != nil {
		t.Fatal(err)
	}
	q := func(k string) string { return fmt.Sprintf("/app/queue/%d", id[k]) }
	for _, c := range []struct {
		who, path string
		form      url.Values
	}{
		{"viewer", q("sitting") + "/next", nil},
		{"viewer", "/app/bookings/" + mine.S("id") + "/fee", url.Values{"kind": {"new"}, "method": {"cash"}}},
		{"manager", q("elsewhere") + "/next", nil},
		{"manager", "/app/bookings/" + other.S("id") + "/step", url.Values{"do": {"skip"}}},
		{"manager", "/app/cash/close", url.Values{"counted": {"0"}}},
		{"manager", "/app/doctors", url.Values{"id": {fmt.Sprint(id["doctor"])}, "name": {"X"}, "speciality": {"Medicine"}}},
		{"manager", "/app/team/invite", url.Values{"email": {"a@x.test"}, "role": {"manager"}}},
		{"editor", "/app/visit/" + mine.S("id"), url.Values{"complaint": {"x"}}},
		{"owner", "/app/visit/" + mine.S("id"), url.Values{"complaint": {"x"}}}, // reads, but does not write for the doctor
		{"editor", "/app/patients/" + mine.S("patient_id") + "/erase", url.Values{"sure": {"1"}}},
		{"editor", "/app/clinic", url.Values{"part": {"tv"}, "renew": {"1"}}},
		{"editor", "/app/pad", url.Values{"kind": {"advice"}, "body": {"x"}}},
		{"stranger", q("sitting") + "/next", nil},
		{"stranger", "/app/bookings/" + mine.S("id") + "/step", url.Values{"do": {"skip"}}},
		{"stranger", "/app/patients/" + mine.S("patient_id") + "/erase", url.Values{"sure": {"1"}}},
		{"stranger", "/app/bookings/" + mine.S("id") + "/move", url.Values{"sitting": {fmt.Sprint(id["later"])}}},
	} {
		uid := id[c.who]
		if c.who == "stranger" {
			uid = stranger
		}
		if w := b.send(uid, "POST", c.path, c.form); w.Code != 403 && w.Code != 404 {
			t.Errorf("%s could post to %s: %d", c.who, c.path, w.Code)
		}
	}
	if n := s.a.DB.Int("SELECT COUNT(*) FROM bookings WHERE status='arrived'"); n != 2 {
		t.Error("something changed", n)
	}
	// a stranger with own rights still finds nothing of this clinic
	for _, p := range []string{q("sitting"), "/app/patients/" + mine.S("patient_id"), "/app/visit/" + mine.S("id"), fmt.Sprintf("/app/doctors/%d", id["doctor"]), "/app/bookings/" + mine.S("id") + "/slip"} {
		if w := b.send(stranger, "GET", p, nil); w.Code != 404 {
			t.Errorf("a stranger got %d on %s", w.Code, p)
		}
	}
}

func TestPublicBooking(t *testing.T) {
	s, ws, id := clinicFor(t)
	b := browser{t, s.a.Handler(), s}
	cl, _ := s.clinic(ws)
	page := fmt.Sprintf("/c/%s/%d", cl.S("slug"), id["doctor"])
	form := func(extra ...string) url.Values {
		f := url.Values{"session": {fmt.Sprint(id["later"])}, "name": {"রহিমা বেগম"}, "age": {"৪৫"}, "phone": {"+880 1700-000001"}, "kind": {"new"}, "consent": {"1"}}
		for i := 0; i < len(extra); i += 2 {
			f.Set(extra[i], extra[i+1])
		}
		return f
	}
	for _, bad := range [][]string{{"consent", ""}, {"phone", "123"}, {"age", ""}, {"name", ""}, {"email", "x"}, {"session", "9999"}, {"session", fmt.Sprint(id["elsewhere"])}} {
		if w := b.send(0, "POST", page, form(bad...)); strings.HasPrefix(w.Header().Get("Location"), "/q/") {
			t.Errorf("%v was accepted", bad)
		}
	}
	w := b.send(0, "POST", page, form())
	link := w.Header().Get("Location")
	if !strings.HasPrefix(link, "/q/") {
		t.Fatal(w.Code, said(w))
	}
	p, _ := s.a.DB.One("SELECT * FROM patients")
	if p.S("phone") != "01700000001" || ageOf(p) != "45" || p.I("consent_at") == 0 || p.S("consent_text") != consentBn {
		t.Error(p)
	}
	if w := b.send(0, "POST", page, form()); strings.HasPrefix(w.Header().Get("Location"), "/q/") || !strings.Contains(said(w), "আগেই") {
		t.Error("the same person got a second serial", said(w))
	}
	if w := b.send(0, "GET", link, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "আপনার সিরিয়াল") {
		t.Error("a new visitor does not see the link in Bangla")
	}
	b.send(0, "POST", link, url.Values{"do": {"move"}, "session": {fmt.Sprint(id["sitting"])}})
	if s.a.DB.Int("SELECT COUNT(*) FROM bookings WHERE sitting_id=? AND moved=1", id["sitting"]) != 1 {
		t.Error("not moved")
	}
	b.send(0, "POST", link, url.Values{"do": {"cancel"}})
	if s.a.DB.Int("SELECT COUNT(*) FROM bookings WHERE status='cancelled' AND cancelled_by='patient'") != 1 {
		t.Error("not cancelled")
	}
	limited := false
	for i := range 40 {
		w := b.send(0, "POST", page, form("phone", fmt.Sprintf("01700000%03d", i+100), "name", "Many"))
		limited = limited || !strings.HasPrefix(w.Header().Get("Location"), "/q/")
	}
	if n := s.a.DB.Int("SELECT COUNT(*) FROM bookings"); !limited || n > 25 {
		t.Errorf("no limit for one address: %d", n)
	}
	if w := b.send(0, "GET", "/q/0000", nil); w.Code != 404 {
		t.Error("unknown link", w.Code)
	}
	_, _ = s.a.DB.Run("UPDATE clinics SET public=0")
	if w := b.send(0, "GET", page, nil); w.Code != 404 {
		t.Error("a hidden clinic is open", w.Code)
	}
}

func TestAPI(t *testing.T) {
	s, ws, id := clinicFor(t)
	h := s.a.Handler()
	for _, k := range []string{"editor", "viewer"} {
		put(t, s, "api_keys", Row{"workspace_id": ws, "name": k, "prefix": "x", "hash": platform.Hash("sk_" + k), "role": k, "created_by": id["owner"]})
	}
	send := func(key, method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer sk_"+key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		out := map[string]any{}
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	body := fmt.Sprintf(`{"sitting_id":%d,"name":"API Person","phone":"01700000009","age":30,"consent":true}`, id["sitting"])
	code, r := send("editor", "POST", "/api/v1/bookings", body)
	if code != 201 || r["serial"] != float64(1) || !strings.HasPrefix(fmt.Sprint(r["link"]), "http://x/q/") {
		t.Fatal(code, r)
	}
	if code, r := send("editor", "POST", "/api/v1/bookings", body); code != 422 || r["error"] != "This patient already has a serial in this session." {
		t.Error(code, r)
	}
	if code, _ := send("editor", "POST", fmt.Sprintf("/api/v1/bookings/%v/step", r["id"]), `{"do":"arrive"}`); code != 200 {
		t.Error(code)
	}
	if code, r := send("editor", "POST", fmt.Sprintf("/api/v1/sittings/%d/next", id["sitting"]), ""); code != 200 || r["status"] != "called" {
		t.Error(code, r)
	}
	if code, r := send("editor", "GET", fmt.Sprintf("/api/v1/sittings/%d/queue", id["sitting"]), ""); code != 200 || len(r["data"].([]any)) != 1 {
		t.Error(code, r)
	}
	for p, want := range map[string][2]int{"/api/v1/doctors": {200, 403}, "/api/v1/sittings": {200, 403}, fmt.Sprintf("/api/v1/sittings/%d/queue", id["sitting"]): {200, 403}, "/api/v1/chambers": {200, 403}, "/api/v1/income": {422, 200}} {
		for i, k := range []string{"editor", "viewer"} {
			if code, _ := send(k, "GET", p, ""); code != want[i] {
				t.Errorf("%s key on %s: %d", k, p, code)
			}
		}
	}
	if code, _ := send("viewer", "POST", "/api/v1/bookings", body); code != 403 {
		t.Error("an accounts key booked", code)
	}
}

func TestDemoData(t *testing.T) {
	a := func() *platform.App { s, _, _ := clinicFor(t); return s.a }()
	if err := a.SeedDemo(Seed); err != nil {
		t.Fatal(err)
	}
	if n := a.DB.Int("SELECT COUNT(*) FROM bookings"); n < 500 {
		t.Error("bookings", n)
	}
	if n := a.DB.Int("SELECT COUNT(*) FROM patients WHERE phone NOT LIKE '01700000%'"); n != 0 {
		t.Error("a demo number does not look invented", n)
	}
}
