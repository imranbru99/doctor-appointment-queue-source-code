package app

import (
	"context"
	"testing"

	"os"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// clinicFor starts a clinic with a doctor who has a login, and one session that runs for the rest of the day.
func clinicFor(t *testing.T) (*service, int64, map[string]int64) {
	t.Helper()
	a, err := platform.New(platform.Config{DataDir: t.TempDir(), Secret: "test", BaseURL: "http://x"}, Brand, os.DirFS("../../web"))
	if err != nil {
		t.Fatal(err)
	}
	x, cancel := context.WithCancel(context.Background())
	cancel() // no background work
	if err := Setup(x, a); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.DB.Close() })
	s, id, ws := &service{a}, map[string]int64{}, int64(0)
	for _, r := range []string{"owner", "manager", "editor", "viewer"} {
		if id[r], err = a.CreateUser("The "+r, r+"@x.test", "a-long-password", "user"); err != nil {
			t.Fatal(err)
		}
		if r == "owner" {
			if ws, err = a.CreateWorkspace("Test Clinic", id[r]); err != nil {
				t.Fatal(err)
			}
			if _, err = a.DB.Run("UPDATE workspaces SET plan='centre' WHERE id=?", ws); err != nil {
				t.Fatal(err)
			}
		} else if err = a.AddMember(ws, id[r], r); err != nil {
			t.Fatal(err)
		}
	}
	id["chamber"] = put(t, s, "chambers", Row{"workspace_id": ws, "name": "Room 1", "area": "Mirpur"})
	id["doctor"] = put(t, s, "doctors", Row{"workspace_id": ws, "user_id": id["manager"], "name": "Dr. One", "speciality": "Medicine", "fee_new": 80000, "fee_follow": 50000, "follow_days": 30, "fee_report": 10000})
	id["other"] = put(t, s, "doctors", Row{"workspace_id": ws, "name": "Dr. Two", "speciality": "Heart", "fee_new": 100000})
	id["sitting"] = session(t, s, ws, id["doctor"], id["chamber"], 0, 30)
	id["elsewhere"] = session(t, s, ws, id["other"], id["chamber"], 0, 30)
	id["later"] = session(t, s, ws, id["doctor"], id["chamber"], 1, 30)
	return s, ws, id
}

func put(t *testing.T, s *service, table string, r Row) int64 {
	t.Helper()
	r["created_at"] = platform.Now()
	id, err := s.a.DB.Insert(table, r)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func session(t *testing.T, s *service, ws, doctor, chamber int64, day, most int) int64 {
	d := addDays(today(), day)
	return put(t, s, "sittings", Row{"workspace_id": ws, "doctor_id": doctor, "chamber_id": chamber, "day": d, "start_min": 0, "end_min": 1439, "starts_at": unixAt(d, 0), "ends_at": unixAt(d, 1440), "max_patients": most, "minutes": 10})
}
