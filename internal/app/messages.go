package app

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// texts of the messages. Doctor, serial, time and link are filled in.
var texts = map[string]string{
	"booked":    "%s: your serial with %s is %s, %s. Expected time %s. Follow the queue and see when to come: %s",
	"moved":     "%s: your serial with %s has moved. New serial %s, %s. Expected time %s. Follow the queue: %s",
	"reminder":  "%s: reminder. Your serial with %s is %s, %s. Expected time %s. Follow the queue or cancel: %s",
	"near":      "%s: it is nearly your turn with %s. Your serial is %s, %s. Expected time %s. Please come now: %s",
	"late":      "%s: %s will start late. Your serial is %s, %s. New expected time %s. Follow the queue: %s",
	"cancelled": "%s: the session of %s is cancelled. This concerns your serial %s, %s. We are sorry. Choose another session here: %s",
}

var kindName = map[string]string{"booked": "Booking", "moved": "New session", "reminder": "Reminder", "near": "Nearly your turn", "late": "Late start", "cancelled": "Session cancelled"}

// tell writes a message for one booking. It is sent by the SMS gateway when one
// is connected and otherwise waits for a person to send it. dedupe keeps the
// same message from being written twice.
func (s *service) tell(booking int64, kind string) {
	b, err := s.a.DB.One("SELECT b.*,p.name,p.phone,p.email,p.erased_at FROM bookings b JOIN patients p ON p.id=b.patient_id WHERE b.id=?", booking)
	if err != nil || b == nil || b.I("erased_at") > 0 {
		return
	}
	ws, l := b.I("workspace_id"), b.S("lang")
	cl, err := s.clinic(ws)
	if err != nil {
		return
	}
	sit, err := s.sitting(s.a.DB, ws, b.I("sitting_id"))
	if err != nil {
		return
	}
	eta := sit.I("starts_at")
	if q, _, err := outlook(s.a.DB, sit); err == nil {
		for _, r := range q {
			if r.I("id") == booking {
				eta = r.I("eta")
			}
		}
	}
	link := s.a.Cfg.BaseURL + "/q/" + b.S("token")
	args := []any{pick(l, cl, "name"), pick(l, sit, "doctor"), b.I("serial"), dayName(l, sit.S("day"))}
	if kind != "cancelled" {
		args = append(args, clockAt(l, eta))
	}
	body := say(l, texts[kind], append(args, link)...)
	key := fmt.Sprintf("%d:%s:%d:%d", booking, kind, b.I("sitting_id"), sit.I("late_min"))
	now := platform.Now()
	if b.S("phone") != "" {
		st := "ready"
		if cl.B("sms_on") && cl.S("sms_url") != "" {
			st = "queued"
		}
		_, _ = s.a.DB.Run("INSERT INTO messages(workspace_id,booking_id,patient_id,doctor_id,dedupe,kind,channel,address,body,status,created_at) VALUES(?,?,?,?,?,?,'phone',?,?,?,?) ON CONFLICT DO NOTHING", ws, booking, b.I("patient_id"), b.I("doctor_id"), key, kind, b.S("phone"), body, st, now)
	}
	if b.S("email") != "" && s.a.Cfg.SMTPHost != "" {
		n, err := s.a.DB.Changed("INSERT INTO messages(workspace_id,booking_id,patient_id,doctor_id,dedupe,kind,channel,address,body,status,sent_at,created_at) VALUES(?,?,?,?,?,?,'email',?,?,'sent',?,?) ON CONFLICT DO NOTHING", ws, booking, b.I("patient_id"), b.I("doctor_id"), key+":email", kind, b.S("email"), body, now, now)
		if err == nil && n > 0 {
			s.a.MailPrivate(b.S("email"), pick(l, cl, "name"), body)
		}
	}
	s.a.Hub.Publish(fmt.Sprintf("ws:%d", ws), "message", Row{})
}

// tellAll writes a message for every booking in one of the given states.
func (s *service) tellAll(sitting int64, kind, states string) int {
	rs, _ := s.a.DB.All("SELECT id FROM bookings WHERE sitting_id=? AND instr(?,','||status||',')>0 ORDER BY serial", sitting, ","+states+",")
	for _, r := range rs {
		s.tell(r.I("id"), kind)
	}
	return len(rs)
}

// near warns the people who are still at home when only a few are left before them.
func (s *service) near(ws, sitting int64) {
	sit, err := s.sitting(s.a.DB, ws, sitting)
	if err != nil || sit.S("status") != "open" {
		return
	}
	q, _, err := outlook(s.a.DB, sit)
	if err != nil {
		return
	}
	for _, b := range q {
		if b.S("status") == "booked" && b.I("ahead") <= 4 {
			s.tell(b.I("id"), "near")
		}
	}
}

// remind writes the reminders for tomorrow in the afternoon and evening.
func (s *service) remind() {
	if at(platform.Now()).Hour() < 14 {
		return
	}
	rs, _ := s.a.DB.All("SELECT id FROM sittings WHERE day=? AND status='planned'", addDays(today(), 1))
	for _, r := range rs {
		bs, _ := s.a.DB.All("SELECT id FROM bookings b WHERE sitting_id=?1 AND status='booked' AND created_at<?2 AND NOT EXISTS(SELECT 1 FROM messages m WHERE m.booking_id=b.id AND m.kind='reminder' AND m.dedupe LIKE b.id||':reminder:'||?1||':%')", r.I("id"), platform.Now()-3*3600)
		for _, b := range bs {
			s.tell(b.I("id"), "reminder")
		}
	}
}

// deliver hands queued messages to the SMS gateway of each clinic.
func (s *service) deliver(x context.Context) {
	now := platform.Now()
	// a crash can leave messages in the sending state
	_, _ = s.a.DB.Run("UPDATE messages SET status='queued' WHERE status='sending' AND next_at<?", now-120)
	_, _ = s.a.DB.Run("UPDATE messages SET status='expired' WHERE status='queued' AND created_at<?", now-3*3600)
	rs, _ := s.a.DB.All("SELECT m.*,c.sms_url,c.sms_secret,c.sms_on FROM messages m JOIN clinics c ON c.workspace_id=m.workspace_id WHERE m.status='queued' AND m.next_at<=? ORDER BY m.id LIMIT 30", now)
	for _, m := range rs {
		if x.Err() != nil {
			return
		}
		id := m.I("id")
		if !m.B("sms_on") || m.S("sms_url") == "" {
			_, _ = s.a.DB.Run("UPDATE messages SET status='ready' WHERE id=?", id)
			continue
		}
		if n, err := s.a.DB.Changed("UPDATE messages SET status='sending',tries=tries+1,next_at=? WHERE id=? AND status='queued'", now, id); err != nil || n == 0 {
			continue
		}
		err := s.post(x, m.S("sms_url"), s.a.Open(m.S("sms_secret")), id, m.S("address"), m.S("body"))
		tries := m.I("tries") + 1
		switch {
		case err == nil:
			_, _ = s.a.DB.Run("UPDATE messages SET status='sent',error='',sent_at=? WHERE id=?", platform.Now(), id)
		case tries >= 4:
			_, _ = s.a.DB.Run("UPDATE messages SET status='failed',error=? WHERE id=?", platform.Trunc(200, err.Error()), id)
		default:
			_, _ = s.a.DB.Run("UPDATE messages SET status='queued',error=?,next_at=? WHERE id=?", platform.Trunc(200, err.Error()), platform.Now()+30*(1<<tries), id)
		}
		s.a.Hub.Publish("ws:"+m.S("workspace_id"), "message", Row{})
	}
}

// post sends one text to a gateway: JSON with id, to and text, signed with HMAC-SHA256.
func (s *service) post(x context.Context, address, secret string, id int64, to, text string) error {
	body, _ := json.Marshal(map[string]any{"id": id, "to": "+88" + to, "text": text})
	rq, err := http.NewRequestWithContext(x, "POST", address, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("the gateway address is not valid")
	}
	h := hmac.New(sha256.New, []byte(secret))
	h.Write(body)
	rq.Header.Set("Content-Type", "application/json")
	rq.Header.Set("X-Signature", "sha256="+hex.EncodeToString(h.Sum(nil)))
	rq.Header.Set("Idempotency-Key", fmt.Sprint(id))
	rs, err := outside(s.a.Cfg.AllowPrivateNet || os.Getenv("ALLOW_PRIVATE_NETWORK") == "true").Do(rq)
	if err != nil {
		if strings.Contains(err.Error(), "private address") {
			return fmt.Errorf("the gateway is on a private address, which is not allowed here")
		}
		return fmt.Errorf("the gateway could not be reached")
	}
	defer rs.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(rs.Body, 1<<16))
	if rs.StatusCode/100 != 2 {
		return fmt.Errorf("the gateway answered with code %d", rs.StatusCode)
	}
	return nil
}

// outside returns an HTTP client that refuses private addresses and redirects.
func outside(private bool) *http.Client {
	d := &net.Dialer{Timeout: 8 * time.Second}
	if !private {
		d.Control = func(_, addr string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(addr)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || reserved(ip) {
				return fmt.Errorf("private address refused")
			}
			return nil
		}
	}
	return &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &http.Transport{DialContext: d.DialContext, DisableKeepAlives: true}}
}

func reserved(ip net.IP) bool {
	for _, c := range []string{"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "::/96", "64:ff9b::/32", "2001::/32", "2002::/16", "fec0::/10"} {
		if _, n, err := net.ParseCIDR(c); err == nil && n.Contains(ip) {
			return true
		}
	}
	return false
}

func whatsapp(phone, text string) string {
	return "https://wa.me/88" + phone + "?text=" + url.QueryEscape(text)
}

func (s *service) messageRoutes() {
	a := s.a
	a.Member("GET /app/messages", "editor", roles(desk, func(c *ctx) error {
		e, show := s.eye(c), c.F("show")
		cond := "m.status='ready'"
		if show == "all" {
			cond = "1=1"
		} else {
			show = "ready"
		}
		rs, err := a.DB.All("SELECT m.*,b.serial,b.token,p.name,s.day,d.name AS doctor,d.name_bn AS doctor_bn FROM messages m JOIN bookings b ON b.id=m.booking_id JOIN patients p ON p.id=m.patient_id JOIN sittings s ON s.id=b.sitting_id JOIN doctors d ON d.id=m.doctor_id WHERE m.workspace_id=? AND "+cond+" AND "+e.only("m.doctor_id")+" ORDER BY m.id DESC LIMIT 150", e.WS)
		if err != nil {
			return err
		}
		for _, r := range rs {
			r["kindname"] = kindName[r.S("kind")]
			if r.S("channel") == "phone" {
				r["wa"] = whatsapp(r.S("address"), r.S("body"))
			}
		}
		cl, err := s.clinic(e.WS)
		if err != nil {
			return err
		}
		return c.Render("messages", Row{"Title": "Messages", "Rows": rs, "Show": show, "SMS": cl.B("sms_on") && cl.S("sms_url") != "", "Mail": a.Cfg.SMTPHost != ""})
	}))
	a.Member("POST /app/messages/{id}", "editor", roles(desk, func(c *ctx) error {
		e := s.eye(c)
		q := "status='sent',sent_at=" + fmt.Sprint(platform.Now())
		from := "'ready','failed','expired'"
		if c.F("do") == "retry" {
			q, from = "status='queued',tries=0,next_at=0,error='',created_at="+fmt.Sprint(platform.Now()), "'failed','expired'"
		}
		n, err := a.DB.Changed("UPDATE messages SET "+q+" WHERE id=? AND workspace_id=? AND status IN("+from+") AND "+e.only("doctor_id"), c.ID("id"), e.WS)
		if err != nil {
			return err
		}
		if n == 0 {
			return platform.ErrNotFound
		}
		a.Hub.Publish(fmt.Sprintf("ws:%d", e.WS), "message", Row{})
		return c.Go("/app/messages?show="+url.QueryEscape(c.F("show")), "Saved.")
	}))
}
