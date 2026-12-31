package app

import (
	"fmt"
	"math/rand"
	"strings"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// Seed fills the demo workspace with an invented clinic. People, numbers and medicines do not exist.
func Seed(a *platform.App, ws, _ int64) error {
	s := &service{a}
	run := func(q string, args ...any) {
		if _, err := a.DB.Run(q, args...); err != nil {
			panic(err)
		}
	}
	for role, name := range map[string]string{"owner": "Shamima Akter", "manager": "Dr. Nusrat Chowdhury", "editor": "Rupa Das", "viewer": "Kamal Hossain"} {
		run("UPDATE users SET name=? WHERE email=?", name, role+"@demo.test")
	}
	if _, err := s.clinic(ws); err != nil {
		return err
	}
	run("UPDATE workspaces SET name='Shapla Doctors Chamber' WHERE id=?", ws)
	run("UPDATE clinics SET slug='shapla',name_bn='শাপলা ডক্টরস চেম্বার',phone='01700-000100',receipt_note='ধন্যবাদ। Please bring this receipt to your next visit.',about='Four doctors in Dhanmondi and Mirpur. Take a serial online and come when it is nearly your turn.',about_bn='ধানমন্ডি ও মিরপুরে চারজন ডাক্তার। অনলাইনে সিরিয়াল নিন, পালা কাছে এলে আসুন।' WHERE workspace_id=?", ws)
	second, err := a.CreateUser("Rafiq Karim", "clinic2@demo.test", "demo-pass-2026", "user")
	if err != nil {
		return err
	}
	ws2, err := a.CreateWorkspace("Mohona Child and Family Care", second)
	if err != nil {
		return err
	}
	if _, err := s.clinic(ws2); err != nil {
		return err
	}
	run("UPDATE clinics SET slug='mohona',name_bn='মোহনা চাইল্ড অ্যান্ড ফ্যামিলি কেয়ার',phone='01700-000200',about='Care for children and mothers in Agrabad.',about_bn='আগ্রাবাদে শিশু ও মায়েদের চিকিৎসা।' WHERE workspace_id=?", ws2)
	doctorUser := a.DB.Int("SELECT id FROM users WHERE email='manager@demo.test'")
	desk := a.DB.Int("SELECT id FROM users WHERE email='editor@demo.test'")
	return a.DB.Tx(func(t *tx) error { return seed(t, a.Cfg.BaseURL, ws, ws2, doctorUser, desk) })
}

func seed(t *tx, base string, ws, ws2, doctorUser, desk int64) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = fmt.Errorf("demo data: %v", v)
		}
	}()
	now := platform.Now()
	add := func(table string, r Row) int64 {
		if _, ok := r["created_at"]; !ok {
			r["created_at"] = now - 60*86400
		}
		id, err := t.Insert(table, r)
		if err != nil {
			panic(err)
		}
		return id
	}
	r := rand.New(rand.NewSource(14))
	room := func(w int64, n, nb, ar, arb, ad, adb, ph string) int64 {
		return add("chambers", Row{"workspace_id": w, "name": n, "name_bn": nb, "area": ar, "area_bn": arb, "address": ad, "address_bn": adb, "phone": ph})
	}
	dh1 := room(ws, "Dhanmondi, Room 1", "ধানমন্ডি, কক্ষ ১", "Dhanmondi", "ধানমন্ডি", "House 00, Road 00, 2nd floor", "বাড়ি ০০, সড়ক ০০, ৩য় তলা", "01700-000101")
	dh2 := room(ws, "Dhanmondi, Room 2", "ধানমন্ডি, কক্ষ ২", "Dhanmondi", "ধানমন্ডি", "House 00, Road 00, 2nd floor", "বাড়ি ০০, সড়ক ০০, ৩য় তলা", "01700-000101")
	mir := room(ws, "Mirpur branch", "মিরপুর শাখা", "Mirpur", "মিরপুর", "Block X, Plot 00", "ব্লক এক্স, প্লট ০০", "01700-000102")
	agr := room(ws2, "Agrabad", "আগ্রাবাদ", "Agrabad", "আগ্রাবাদ", "Building 00, 1st floor", "ভবন ০০, ২য় তলা", "01700-000200")
	doctor := func(w, user int64, n, nb, sp, dg, dgb, ab, abb string, fn, ff, fd, fr int64) int64 {
		return add("doctors", Row{"workspace_id": w, "user_id": user, "name": n, "name_bn": nb, "speciality": sp, "degrees": dg, "degrees_bn": dgb, "reg_no": fmt.Sprintf("DEMO-%04d", r.Intn(9999)), "about": ab, "about_bn": abb, "fee_new": fn * 100, "fee_follow": ff * 100, "follow_days": fd, "fee_report": fr * 100, "foot": "পরবর্তী সাক্ষাতে এই ব্যবস্থাপত্র সঙ্গে আনবেন।"})
	}
	d1 := doctor(ws, doctorUser, "Dr. Nusrat Chowdhury", "ডা. নুসরাত চৌধুরী", "Medicine", "MBBS, FCPS (Medicine)", "এমবিবিএস, এফসিপিএস (মেডিসিন)", "Sees adults with fever, high blood pressure, diabetes and other general illness.", "জ্বর, উচ্চ রক্তচাপ, ডায়াবেটিসসহ সাধারণ রোগের চিকিৎসা দেন।", 900, 600, 30, 0)
	d2 := doctor(ws, 0, "Dr. Imtiaz Kabir", "ডা. ইমতিয়াজ কবির", "Heart", "MBBS, MD (Cardiology)", "এমবিবিএস, এমডি (কার্ডিওলজি)", "Bring earlier ECG and echo reports to the visit.", "আগের ইসিজি ও ইকো রিপোর্ট সঙ্গে আনুন।", 1200, 800, 30, 300)
	d3 := doctor(ws, 0, "Dr. Sadia Rahman", "ডা. সাদিয়া রহমান", "Child health", "MBBS, DCH", "এমবিবিএস, ডিসিএইচ", "Sees children from birth to 14 years.", "জন্ম থেকে ১৪ বছর বয়সী শিশুদের দেখেন।", 800, 500, 21, 0)
	d4 := doctor(ws, 0, "Dr. Anwar Hasan", "ডা. আনোয়ার হাসান", "Skin", "MBBS, DDV", "এমবিবিএস, ডিডিভি", "", "", 1000, 700, 30, 200)
	d5 := doctor(ws2, 0, "Dr. Tahmina Islam", "ডা. তাহমিনা ইসলাম", "Child health", "MBBS, MCPS (Paediatrics)", "এমবিবিএস, এমসিপিএস (শিশু)", "", "", 700, 400, 30, 0)
	d6 := doctor(ws2, 0, "Dr. Laila Yasmin", "ডা. লায়লা ইয়াসমিন", "Gynaecology and obstetrics", "MBBS, DGO", "এমবিবিএস, ডিজিও", "", "", 900, 600, 30, 200)
	wd := func(k int) int64 { return int64((int(at(now).Weekday()) + k + 7) % 7) }
	rule := func(w, d, ch, from, to, most, each int64, days ...int) {
		for _, k := range days { // days counted from today, 0 is left out where today is written by hand
			add("schedules", Row{"workspace_id": w, "doctor_id": d, "chamber_id": ch, "weekday": wd(k), "start_min": from, "end_min": to, "max_patients": most, "minutes": each})
		}
	}
	rule(ws, d1, dh1, 1020, 1260, 28, 9, 1, 2, 4, 5)
	rule(ws, d2, dh2, 1080, 1290, 20, 12, 1, 3, 5)
	rule(ws, d3, mir, 600, 780, 24, 8, 1, 2, 3, 6)
	rule(ws, d4, mir, 1050, 1230, 18, 10, 2, 4)
	rule(ws2, d5, agr, 960, 1140, 25, 8, 1, 2, 3, 4, 6)
	rule(ws2, d6, agr, 1020, 1200, 18, 10, 2, 5)

	names := []struct{ n, sex string }{{"Abdul Karim", "m"}, {"Rahima Begum", "f"}, {"Sumaiya Haque", "f"}, {"Jahangir Alam", "m"}, {"Moushumi Sarkar", "f"}, {"Tareq Aziz", "m"}, {"Nasima Khatun", "f"}, {"Biplob Saha", "m"}, {"Farida Yasmin", "f"}, {"Shafiqul Islam", "m"}, {"Mitu Akter", "f"}, {"Delwar Hossain", "m"}, {"Papia Sultana", "f"}, {"Sohel Rana", "m"}, {"Anika Tabassum", "f"}, {"Habibur Rahman", "m"}, {"Shirin Akhter", "f"}, {"Mizanur Rahman", "m"}, {"Kohinoor Begum", "f"}, {"Ratan Kumar Dey", "m"}, {"Lubna Jahan", "f"}, {"Azizul Hakim", "m"}, {"Rokeya Khanam", "f"}, {"Nayeem Hasan", "m"}, {"Sabina Yesmin", "f"}, {"Golam Mostafa", "m"}, {"Tania Ferdous", "f"}, {"Uttam Barua", "m"}, {"Salma Parvin", "f"}, {"Rezaul Haque", "m"}, {"Jesmin Ara", "f"}, {"Faisal Mahmud", "m"}, {"Hosne Ara", "f"}, {"Sajib Ahmed", "m"}, {"Monira Sultana", "f"}, {"Kazi Rashed", "m"}, {"Priya Biswas", "f"}, {"Shahin Mia", "m"}, {"Nargis Akter", "f"}, {"Liton Mollah", "m"}, {"আয়েশা সিদ্দিকা", "f"}, {"মো. রুবেল হোসেন", "m"}, {"সেলিনা আক্তার", "f"}, {"আব্দুল মান্নান", "m"}}
	year := int64(at(now).Year())
	person := func(w int64, i int, kid bool) int64 {
		n := names[i%len(names)]
		if i >= len(names) { // more people: another first name with another last name
			a, b := names[(i*7)%40], names[(i*11+i/40)%40]
			n.sex = a.sex
			n.n = strings.Fields(a.n)[0] + " " + map[string][]string{"m": {"Hossain", "Rahman", "Ahmed", "Uddin", "Miah", "Chakma"}, "f": {"Begum", "Akter", "Khatun", "Sultana", "Roy", "Jahan"}}[a.sex][(i/40+len(b.n))%6]
		}
		age := int64(19 + r.Intn(58))
		name := n.n
		if kid {
			age = int64(1 + r.Intn(12))
			name = []string{"Arham", "Nabila", "Ayan", "Tasnia", "Rafan", "Mehrin", "Zayan", "Inaya", "Siam", "Oishi", "Adiba", "Fahim"}[i%12] + " " + []string{"Hossain", "Karim", "Rahman", "Islam"}[i/12%4]
		}
		p := Row{"workspace_id": w, "name": name, "phone": fmt.Sprintf("01700000%03d", 300+(i*7)%700), "born": year - age, "sex": n.sex, "last_at": now - int64(r.Intn(20))*86400}
		if r.Intn(3) > 0 {
			p["consent_at"], p["consent_by"], p["consent_text"] = now-int64(5+r.Intn(30))*86400, []string{"online", "desk"}[r.Intn(2)], consentEn
		}
		return add("patients", p)
	}
	adults, kids := []int64{}, []int64{}
	for i := range 330 {
		adults = append(adults, person(ws, i, false))
	}
	for i := range 140 {
		kids = append(kids, person(ws, i, true))
	}
	fees := map[int64][3]int64{d1: {90000, 60000, 0}, d2: {120000, 80000, 30000}, d3: {80000, 50000, 0}, d4: {100000, 70000, 20000}}
	receipt := int64(0)
	pay := func(b, d int64, kind string, when, closing int64) int64 {
		receipt++
		f := fees[d][map[string]int{"new": 0, "follow": 1, "report": 2}[kind]]
		off, why := int64(0), ""
		if r.Intn(14) == 0 && f > 0 {
			off, why = 20000, []string{"Known patient", "Asked by the doctor", "Student"}[r.Intn(3)]
		}
		add("payments", Row{"workspace_id": ws, "booking_id": b, "doctor_id": d, "receipt_no": receipt, "type": "fee", "kind": kind, "fee": f, "discount": off, "reason": why, "amount": f - off, "method": []string{"cash", "cash", "cash", "bkash", "nagad"}[r.Intn(5)], "taken_by": desk, "day": dayOf(when), "closing_id": closing, "created_at": when})
		return f - off
	}
	sitting := func(d, ch, day0, from, to, most, each int64, st string) int64 {
		day := addDays(dayOf(now), int(day0))
		x := Row{"workspace_id": ws, "doctor_id": d, "chamber_id": ch, "day": day, "start_min": from, "end_min": to, "starts_at": unixAt(day, from), "ends_at": unixAt(day, to), "max_patients": most, "minutes": each, "status": st}
		if st == "open" || st == "ended" {
			x["started_at"] = unixAt(day, from) + int64(r.Intn(14))*60
		}
		if st == "ended" {
			x["ended_at"] = unixAt(day, to)
		}
		return add("sittings", x)
	}
	complaints := []string{"Fever for three days, body ache", "Headache, poor sleep", "Cough for a week", "Burning in the stomach after meals", "Weakness, dizziness in the morning", "Routine check of blood pressure"}
	meds := [][4]string{{"Tab. Samplol 500 mg", "১+১+১", "খাওয়ার পরে", "৫ দিন"}, {"Cap. Demopra 20 mg", "১+০+১", "খাওয়ার ৩০ মিনিট আগে", "১৪ দিন"}, {"Tab. Testidin 10 mg", "০+০+১", "রাতে খাওয়ার পরে", "১০ দিন"}, {"Tab. Exampril 5 mg", "১+০+০", "সকালে", "চলবে"}, {"Syr. Mocktuss 100 ml", "২ চামচ ৩ বার", "খাওয়ার পরে", "৭ দিন"}, {"Tab. Placevit", "০+১+০", "দুপুরে খাওয়ার পরে", "৩০ দিন"}}
	advice := []string{"পর্যাপ্ত পানি পান করবেন।", "বেশি লবণ ও ভাজা খাবার এড়িয়ে চলবেন।", "প্রতিদিন ৩০ মিনিট হাঁটবেন।", "নিয়মিত রক্তচাপ মেপে লিখে রাখবেন।", "শ্বাসকষ্ট বা বুকে ব্যথা হলে দ্রুত হাসপাতালে যাবেন।", "রিপোর্ট নিয়ে আসবেন।"}
	tests := []string{"CBC", "RBS", "Serum creatinine", "Urine R/E", "ECG", "Chest X-ray P/A view"}
	for _, m := range meds {
		add("pads", Row{"workspace_id": ws, "doctor_id": d1, "kind": "medicine", "body": m[0], "dose": m[1], "timing": m[2], "days": m[3]})
	}
	for _, x := range advice {
		add("pads", Row{"workspace_id": ws, "doctor_id": d1, "kind": "advice", "body": x})
	}
	for _, x := range tests {
		add("pads", Row{"workspace_id": ws, "doctor_id": d1, "kind": "test", "body": x})
	}
	visit := func(b, d, p, when int64) {
		k := r.Intn(len(complaints))
		v := add("visits", Row{"workspace_id": ws, "booking_id": b, "doctor_id": d, "patient_id": p, "bp": fmt.Sprintf("%d/%d", 110+r.Intn(5)*10, 70+r.Intn(3)*10), "pulse": fmt.Sprint(68 + r.Intn(24)), "temp": fmt.Sprintf("%.1f", 98+float64(r.Intn(30))/10), "weight": fmt.Sprint(48 + r.Intn(38)), "complaint": complaints[k], "diagnosis": []string{"Viral fever", "Tension headache", "Common cold", "Acidity", "For observation", "Hypertension, follow-up"}[k], "tests": tests[r.Intn(6)], "advice": advice[k] + "\n" + advice[(k+1+r.Intn(5))%6], "updated_at": when, "created_at": when})
		for _, i := range r.Perm(len(meds))[:1+r.Intn(3)] {
			m := meds[i]
			addRx(t, Row{"workspace_id": ws, "visit_id": v, "medicine": m[0], "dose": m[1], "timing": m[2], "days": m[3]})
		}
	}
	seen := map[[2]int64]bool{}
	// four weeks of finished sessions
	for day0 := int64(-28); day0 < 0; day0++ {
		sum, hand, n := int64(0), int64(0), int64(0)
		day := addDays(dayOf(now), int(day0))
		weekday := int64(at(unixAt(day, 700)).Weekday())
		type slot struct{ d, ch, from, to, most, each int64 }
		slots := []slot{}
		for _, x := range []struct {
			slot
			days []int
		}{{slot{d1, dh1, 1020, 1260, 28, 9}, []int{0, 1, 2, 4, 5}}, {slot{d2, dh2, 1080, 1290, 20, 12}, []int{0, 1, 3, 5}}, {slot{d3, mir, 600, 780, 24, 8}, []int{1, 2, 3, 6}}, {slot{d4, mir, 1050, 1230, 18, 10}, []int{2, 4}}} {
			for _, k := range x.days {
				if wd(k) == weekday {
					slots = append(slots, x.slot)
				}
			}
		}
		if len(slots) == 0 {
			continue
		}
		z := add("closings", Row{"workspace_id": ws, "day": day, "receipts": 0, "total": 0, "cash": 0, "other": 0, "counted": 0, "closed_by": desk, "created_at": unixAt(day, 1330)})
		for _, x := range slots {
			sit := sitting(x.d, x.ch, day0, x.from, x.to, x.most, x.each, "ended")
			pool := adults
			if x.d == d3 {
				pool = kids
			}
			clock := t.Int("SELECT started_at FROM sittings WHERE id=?", sit)
			count := int(x.most) - 3 - r.Intn(int(x.most)/2)
			for i, pi := range r.Perm(len(pool))[:count] {
				p := pool[pi]
				kind := "new"
				if seen[[2]int64{p, x.d}] {
					kind = "follow"
				} else if r.Intn(9) == 0 {
					kind = "report"
				}
				b := Row{"workspace_id": ws, "sitting_id": sit, "doctor_id": x.d, "patient_id": p, "serial": i + 1, "pos": i + 1, "token": platform.Token(16), "kind": kind, "source": []string{"online", "online", "phone", "phone", "walkin"}[r.Intn(5)], "created_at": unixAt(day, x.from) - int64(3+r.Intn(60))*3600}
				switch k := r.Intn(20); {
				case k == 0:
					b["status"], b["cancelled_by"] = "cancelled", "patient"
				case k < 3:
					b["status"] = "no_show"
				default:
					long := (float64(x.each) + r.NormFloat64()*2.5) * 60
					if kind == "report" {
						long /= 2
					}
					long = max(long, 150)
					b["status"], b["arrived_at"], b["called_at"], b["in_at"], b["out_at"], b["calls"] = "done", clock-int64(5+r.Intn(38))*60, clock, clock+40, clock+int64(long), 1
					clock += int64(long) + 20
				}
				id := add("bookings", b)
				if b["status"] == "done" {
					seen[[2]int64{p, x.d}] = true
					got := pay(id, x.d, kind, b["out_at"].(int64), z)
					sum, n = sum+got, n+1
					if t.Int("SELECT COUNT(*) FROM payments WHERE booking_id=? AND method='cash'", id) > 0 {
						hand += got
					}
					if x.d == d1 || x.d == d2 {
						visit(id, x.d, p, b["out_at"].(int64))
					}
				}
			}
			if _, err := t.Run("UPDATE sittings SET last_serial=? WHERE id=?", count, sit); err != nil {
				return err
			}
		}
		counted, note := hand, ""
		if day0 == -9 {
			counted, note = hand-5000, "50 taka short, change given twice"
		}
		if _, err := t.Run("UPDATE closings SET receipts=?,total=?,cash=?,other=?,counted=?,note=? WHERE id=?", n, sum, hand, sum-hand, counted, note, z); err != nil {
			return err
		}
	}
	// a session that is running now, one that is about to start and one that starts late
	minute := int64(at(now).Hour()*60 + at(now).Minute())
	start := min(max((minute-80)/5*5, 0), 1230)
	live := sitting(d1, dh1, 0, start, min(start+240, 1439), 28, 9, "open")
	begin := max(now-78*60, unixAt(dayOf(now), 0))
	if _, err := t.Run("UPDATE sittings SET started_at=?,starts_at=? WHERE id=?", begin, unixAt(dayOf(now), start), live); err != nil {
		return err
	}
	who := r.Perm(len(adults))
	clock, used := begin, 0
	give := func(sit, d int64, serial int, status string, extra Row) (int64, int64) {
		p := adults[who[used]]
		if d == d3 {
			p = kids[used%len(kids)]
		}
		used++
		kind := "new"
		if seen[[2]int64{p, d}] {
			kind = "follow"
		}
		b := Row{"workspace_id": ws, "sitting_id": sit, "doctor_id": d, "patient_id": p, "serial": serial, "pos": serial, "token": platform.Token(16), "kind": kind, "status": status, "source": []string{"online", "phone", "online"}[serial%3], "created_at": now - int64(4+serial)*3600}
		for k, v := range extra {
			b[k] = v
		}
		id := add("bookings", b)
		if _, err := t.Run("UPDATE sittings SET last_serial=MAX(last_serial,?) WHERE id=?", serial, sit); err != nil {
			panic(err)
		}
		if status == "done" || status == "in_room" || (status == "arrived" && serial%2 == 0) {
			pay(id, d, kind, now-int64(60-serial)*60, 0)
		}
		return id, p
	}
	for i := 1; i <= 7; i++ {
		if i == 4 {
			give(live, d1, i, "no_show", nil)
			continue
		}
		end := clock + int64(8+r.Intn(6))*60
		id, p := give(live, d1, i, "done", Row{"arrived_at": clock - 900, "called_at": clock, "in_at": clock + 30, "out_at": end, "calls": 1})
		visit(id, d1, p, end)
		clock = end + 15
	}
	id, p := give(live, d1, 8, "in_room", Row{"arrived_at": now - 2700, "called_at": now - 260, "in_at": now - 220, "calls": 1, "kind": "follow", "reason": "Fever is back since Sunday"})
	old := t.Int("SELECT COUNT(*) FROM visits WHERE patient_id=? AND doctor_id=?", p, d1)
	if old == 0 {
		// the patient in the room should have a history
		if _, err := t.Run("UPDATE bookings SET patient_id=(SELECT v.patient_id FROM visits v WHERE v.doctor_id=? AND NOT EXISTS(SELECT 1 FROM bookings b WHERE b.sitting_id=? AND b.patient_id=v.patient_id) GROUP BY v.patient_id ORDER BY COUNT(*) DESC LIMIT 1) WHERE id=?", d1, live, id); err != nil {
			return err
		}
	}
	give(live, d1, 9, "called", Row{"arrived_at": now - 1980, "called_at": now - 35, "calls": 1})
	give(live, d1, 10, "arrived", Row{"arrived_at": now - 1500, "source": "phone"})
	give(live, d1, 11, "skipped", Row{"arrived_at": now - 2400})
	give(live, d1, 12, "arrived", Row{"arrived_at": now - 900})
	for i := 13; i <= 18; i++ {
		give(live, d1, i, "booked", nil)
	}
	give(live, d1, 19, "arrived", Row{"arrived_at": now - 420, "source": "walkin", "priority": 1, "priority_reason": "Elderly"})
	give(live, d1, 20, "cancelled", Row{"cancelled_by": "patient"})
	soon := min((minute+50)/5*5, 1300)
	next := sitting(d2, dh2, 0, soon, min(soon+210, 1439), 20, 12, "planned")
	for i := 1; i <= 11; i++ {
		give(next, d2, i, map[bool]string{true: "arrived", false: "booked"}[i < 3], map[bool]Row{true: {"arrived_at": now - 600}}[i < 3])
	}
	if _, err := t.Run("UPDATE sittings SET late_min=30,resume_at=starts_at+1800,notice='ডাক্তার হাসপাতাল থেকে রওনা হয়েছেন।' WHERE id=?", next); err != nil {
		return err
	}
	for _, w := range []int64{ws, ws2} {
		if err := plan(t, w); err != nil {
			return err
		}
	}
	// bookings for the coming days
	coming, err := t.All("SELECT id,doctor_id,max_patients FROM sittings WHERE workspace_id=? AND day>? ORDER BY day LIMIT 9", ws, dayOf(now))
	if err != nil {
		return err
	}
	for k, c := range coming {
		n := int(c.I("max_patients")) * (90 - k*9) / 100
		if k == 1 {
			n = int(c.I("max_patients"))
		}
		used = k * 7
		for i := 1; i <= n; i++ {
			if used >= len(who) || (c.I("doctor_id") == d3 && i > len(kids)) {
				break
			}
			give(c.I("id"), c.I("doctor_id"), i, "booked", nil)
		}
	}
	bs, err := t.All("SELECT b.*,p.name,p.phone FROM bookings b JOIN patients p ON p.id=b.patient_id WHERE b.sitting_id=? AND b.status='booked' ORDER BY serial LIMIT 5", next)
	if err != nil {
		return err
	}
	for i, b := range bs {
		add("messages", Row{"workspace_id": ws, "booking_id": b.I("id"), "patient_id": b.I("patient_id"), "doctor_id": d2, "dedupe": fmt.Sprintf("%d:late:%d:30", b.I("id"), next), "kind": "late", "channel": "phone", "address": b.S("phone"), "status": "ready", "created_at": now - int64(600+i), "body": say("bn", texts["late"], "শাপলা ডক্টরস চেম্বার", "ডা. ইমতিয়াজ কবির", b.I("serial"), dayName("bn", dayOf(now)), clockAt("bn", unixAt(dayOf(now), soon+30+int64(i)*12)), base+"/q/"+b.S("token"))})
	}
	add("holidays", Row{"workspace_id": ws, "doctor_id": d4, "from_day": addDays(dayOf(now), 16), "to_day": addDays(dayOf(now), 17), "reason": "Conference"})
	if _, err = t.Run("UPDATE clinics SET last_receipt=? WHERE workspace_id=?", receipt, ws); err != nil {
		return err
	}
	_, err = t.Run("INSERT INTO usage(workspace_id,metric,month,n) VALUES(?,'serials',?,312) ON CONFLICT DO UPDATE SET n=312", ws, at(now).UTC().Format("2006-01"))
	return err
}

func addRx(t *tx, r Row) {
	if _, err := t.Insert("rx", r); err != nil {
		panic(err)
	}
}
