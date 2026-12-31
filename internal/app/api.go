package app

import (
	"encoding/json"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

func only(r Row, keys ...string) Row {
	out := Row{}
	for _, k := range keys {
		out[k] = r[k]
	}
	return out
}

func moment(r Row, k string) any {
	if r.I(k) == 0 {
		return nil
	}
	return at(r.I(k)).Format("2006-01-02T15:04:05-07:00")
}

func (s *service) apiRoutes() {
	a := s.a
	// a refusal keeps its English text in the API
	api := func(pattern, min string, h platform.Handler) {
		a.API(pattern, min, func(c *ctx) error {
			c.Lang = "en"
			return speak(c, h(c))
		})
	}
	api("GET /api/v1/doctors", "editor", func(c *ctx) error {
		rs, err := a.DB.All("SELECT * FROM doctors WHERE workspace_id=? ORDER BY id", c.WSID())
		out := []Row{}
		for _, r := range rs {
			out = append(out, only(r, "id", "name", "name_bn", "speciality", "degrees", "fee_new", "fee_follow", "follow_days", "fee_report", "active"))
		}
		if err != nil {
			return err
		}
		return c.JSON(200, Row{"data": out})
	})
	sit := func(r Row) Row {
		o := only(r, "id", "doctor_id", "doctor", "chamber_id", "chamber", "day", "status", "max_patients", "taken", "waiting", "seen", "now_serial", "late_min", "notice")
		o["starts_at"], o["ends_at"] = moment(r, "starts_at"), moment(r, "ends_at")
		o["free"] = max(0, r.I("max_patients")-r.I("taken"))
		return o
	}
	api("GET /api/v1/sittings", "editor", func(c *ctx) error {
		day := c.F("day")
		if day == "" {
			day = today()
		}
		if !validDay(day) {
			return bad(c, "Use a day such as 2027-01-31.")
		}
		rs, err := s.sittings(c.WSID(), "s.day=? ORDER BY s.start_min,s.id", day)
		if err != nil {
			return err
		}
		for i, r := range rs {
			rs[i] = sit(r)
		}
		return c.JSON(200, Row{"data": rs})
	})
	serial := func(b Row) Row {
		o := only(b, "id", "serial", "status", "kind", "source", "priority", "sitting_id", "doctor_id")
		o["link"] = a.Cfg.BaseURL + "/q/" + b.S("token")
		return o
	}
	api("GET /api/v1/sittings/{id}/queue", "editor", func(c *ctx) error {
		r, err := s.sitting(a.DB, c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		q, pace, err := outlook(a.DB, r)
		if err != nil {
			return err
		}
		out := []Row{}
		for _, b := range q {
			o := serial(b)
			o["patient"], o["phone"], o["ahead"], o["expected_at"] = b.S("name"), b.S("phone"), b["ahead"], moment(b, "eta")
			out = append(out, o)
		}
		return c.JSON(200, Row{"minutes_per_patient": pace, "data": out})
	})
	api("POST /api/v1/bookings", "editor", func(c *ctx) error {
		var in struct {
			Sitting                                              int64 `json:"sitting_id"`
			Age                                                  *int64
			Name, Phone, Email, Sex, Address, Kind, Reason, Lang string
			Consent                                              bool
		}
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return bad(c, "Send a JSON object.")
		}
		p, ok := phone(in.Phone)
		if !ok || strings.TrimSpace(in.Name) == "" {
			return bad(c, "Enter a name and a mobile number with 11 digits.")
		}
		mail, ok := email(in.Email)
		if !ok {
			return bad(c, "The email address is not valid.")
		}
		w := want{Sitting: in.Sitting, Name: in.Name, Phone: p, Email: mail, Sex: sex(in.Sex), Addr: platform.Trunc(200, in.Address), Kind: in.Kind, Reason: in.Reason, Lang: in.Lang, Source: "phone", By: c.UID()}
		if in.Age != nil {
			w.Born = born(Row{"n": *in.Age}.S("n"))
		}
		if in.Consent {
			cl, err := s.clinic(c.WSID())
			if err != nil {
				return err
			}
			w.Consent, w.ConsentBy = pick(langOf(in.Lang), cl, "consent"), "api"
		}
		b, err := s.book(c.WSID(), w)
		if err != nil {
			return err
		}
		s.tell(b.I("id"), "booked")
		s.moved(c.WSID(), b.I("sitting_id"))
		return c.JSON(201, serial(b))
	})
	api("POST /api/v1/bookings/{id}/step", "editor", func(c *ctx) error {
		var in struct{ Do, Reason string }
		if json.NewDecoder(c.R.Body).Decode(&in) != nil {
			return bad(c, "Send a JSON object.")
		}
		switch in.Do {
		case "arrive", "return", "in", "done", "skip", "no_show", "cancel", "priority":
		default:
			return bad(c, "Use one of: arrive, return, in, done, skip, no_show, cancel, priority.")
		}
		b, err := s.step(c.WSID(), c.ID("id"), in.Do, in.Reason)
		if err != nil {
			return err
		}
		s.moved(c.WSID(), b.I("sitting_id"))
		return c.JSON(200, serial(b))
	})
	api("POST /api/v1/sittings/{id}/next", "editor", func(c *ctx) error {
		b, err := s.next(c.WSID(), c.ID("id"))
		if err != nil {
			return err
		}
		s.moved(c.WSID(), b.I("sitting_id"))
		return c.JSON(200, serial(b))
	})
	// the only product data an accounts key can read
	api("GET /api/v1/income", "viewer", func(c *ctx) error {
		from, to := span(c)
		e := eye{WS: c.WSID(), Role: "viewer"}
		rs, t, err := s.income(e, from, to)
		if err != nil {
			return err
		}
		if c.Role != "viewer" && c.Role != "owner" {
			return bad(c, "This needs a key for accounts.")
		}
		return c.JSON(200, Row{"from": from, "to": to, "data": rs, "total": t})
	})
}
