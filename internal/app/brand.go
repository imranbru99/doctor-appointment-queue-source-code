package app

import "github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"

// Brand is the product description used on every page.
var Brand = platform.Brand{
	Name: "Palakrom", Tagline: "Serial booking and a live queue for doctor chambers",
	Description: "Palakrom is a self-hosted doctor appointment and waiting queue system for chambers and small clinics in Bangladesh. Patients book a serial without an account, follow the queue on their phone and come when it is nearly their turn.",
	Repo:        "https://github.com/imranbru99/doctor-appointment-queue-source-code",
	Currency:    "৳", CurrencyCode: "BDT",
	Features: []platform.Feature{
		{Icon: "clock", Title: "Expected times that follow the doctor", Text: "The time for each serial is calculated from the visits finished in this session, from breaks and from delays."},
		{Icon: "list", Title: "Serials without double numbers", Text: "Phone, desk and online bookings draw from one list. Two people can never get the same number, and the maximum holds."},
		{Icon: "globe", Title: "A public page for the clinic", Text: "Patients search by speciality and area, see the next free sessions and book without an account."},
		{Icon: "bell", Title: "Waiting room screen", Text: "A TV shows and calls the numbers with a chime and, where the device has a voice, in Bangla or English. Names never appear."},
		{Icon: "file", Title: "Prescriptions on your pad", Text: "The doctor writes with own lists for medicines, advice and tests and prints on the letterhead with adjustable margins."},
		{Icon: "card", Title: "Fees and daily closing", Text: "New, follow-up and report fees, discounts with a reason, printed receipts and a cash count at the end of the day."},
		{Icon: "mail", Title: "Messages ready to send", Text: "Booking, reminder, delay and cancellation texts can be copied, opened in WhatsApp or sent by your own SMS gateway."},
		{Icon: "shield", Title: "Care with patient data", Text: "Consent, a log of who opened a record, export and removal for each patient, and a time after which records are erased."},
	},
	FAQ: []platform.QA{
		{Q: "Is this an emergency service?", A: "No. In an emergency call 999 or go to the nearest hospital. Reception can give priority to someone who is already at the chamber."},
		{Q: "Do patients need an app or an account?", A: "No. They book in the browser with name, age and mobile number and get a private link to follow the queue."},
		{Q: "How exact is the expected time?", A: "It is an estimate. It starts with the minutes the clinic plans for one patient and moves with the last eight visits of the session. A long visit can still change everything, so patients should look again before they leave home."},
		{Q: "What happens when a patient misses the call?", A: "Reception skips the serial. When the patient is back, the serial goes in after the next two waiting people."},
		{Q: "Can reception read the doctor’s notes?", A: "No. Reception sees bookings, contact data and fees. Notes and prescriptions open only for the doctor who wrote them and for the clinic admin, and each opening is logged."},
		{Q: "Does the software suggest medicines?", A: "No. It gives no medical advice and checks no dose. The doctor writes everything, with own lists to save typing."},
		{Q: "Can it send SMS by itself?", A: "Yes, when you connect a gateway. The app sends signed JSON to a web address you enter, and you connect it with your SMS provider. Without a gateway the texts are ready for copying or WhatsApp."},
	},
	Plans: []platform.Plan{
		{Key: "free", Name: "Single chamber", Blurb: "For one doctor with one chamber.", Limits: map[string]int64{"serials": 150, "doctors": 1, "chambers": 1, "seats": 3}, Perks: []string{"1 doctor, 1 chamber", "150 serials a month", "3 logins"}},
		{Key: "clinic", Name: "Clinic", Blurb: "For a few doctors who share a reception.", Price: 120000, Limits: map[string]int64{"serials": 3000, "doctors": 8, "chambers": 8, "seats": 15}, Perks: []string{"8 doctors, 8 chambers", "3,000 serials a month", "15 logins"}},
		{Key: "centre", Name: "Consultation centre", Blurb: "For many doctors on several floors.", Price: 350000, Limits: map[string]int64{"serials": -1, "doctors": -1, "chambers": -1, "seats": -1}, Perks: []string{"Unlimited doctors and chambers", "Unlimited serials", "Unlimited logins"}},
	},
	Nav: []platform.NavItem{
		{Href: "/app/room", Label: "My room", Icon: "users", Min: "manager", Only: "owner,manager"},
		{Href: "/app/queue", Label: "Queue", Icon: "list", Min: "editor"},
		{Href: "/app/sittings", Label: "Sessions", Icon: "clock", Min: "editor"},
		{Href: "/app/patients", Label: "Patients", Icon: "folder", Min: "editor"},
		{Href: "/app/messages", Label: "Messages", Icon: "chat", Min: "editor"},
		{Href: "/app/cash", Label: "Cash", Icon: "card", Min: "editor", Only: "owner,editor"},
		{Href: "/app/reports", Label: "Reports", Icon: "chart", Min: "viewer"},
		{Href: "/app/pad", Label: "Prescription pad", Icon: "file", Min: "manager", Only: "owner,manager"},
		{Href: "/app/doctors", Label: "Doctors", Icon: "book", Min: "editor"},
		{Href: "/app/chambers", Label: "Chambers", Icon: "home", Min: "editor"},
		{Href: "/app/clinic", Label: "Clinic", Icon: "globe", Min: "owner"},
	},
	Metrics: map[string]string{"serials": "serials"},
	Roles:   map[string]string{"owner": "Clinic admin", "manager": "Doctor", "editor": "Reception", "viewer": "Accounts"},
	RoleInfo: []platform.QA{
		{Q: "Clinic admin", A: "Everything: doctors, schedule, clinic settings, logins, plan, reports, export and removal of patients. Can read notes, and every opening is logged."},
		{Q: "Doctor", A: "The own queue, own patients, notes, prescriptions, own lists and own income. The login is linked to a doctor profile by the clinic admin."},
		{Q: "Reception", A: "Bookings, queue, contact data of patients, fees, messages and the daily closing. No clinical notes."},
		{Q: "Accounts", A: "Money reports and cash closings only. No patients and no queue."},
	},
	Privacy: []platform.QA{
		{Q: "Patients", A: "A clinic stores the name, mobile number, age, bookings, fees and the notes of the doctor. The patient agrees to a text before booking online. The clinic decides how long records are kept and can export or erase them."},
		{Q: "Who can see a patient record", A: "Reception sees bookings and contact data. Notes open for the doctor who wrote them and for the clinic admin. Each opening is written into a log."},
		{Q: "Private links", A: "The link for a serial shows the name and the place in the queue to everyone who has it. The waiting room screen shows numbers only."},
	},
	Post: platform.Post{Title: "Why the corridor is full at six", Summary: "Everybody comes at the start because nobody knows better. A number that moves changes that.",
		Body: "A chamber gives out forty serials for five o'clock. All forty people hear the same time, so many of them arrive around it, with a relative. The first patient goes in at half past five. Serial 35 waits for four hours.\n\nThe serial number was never the problem. The missing part is a time that belongs to the number, and a way to see when that time moves.\n\nThree habits help, with or without software. Plan the minutes for one patient from last week's sessions and not from hope. Tell people about a delay before they leave home. And decide in advance what happens to someone who misses a call, so that nobody has to stand at the door to be safe.\n\nPalakrom was built around these three habits."},
	About: []string{
		"Palakrom comes from the Bangla word পালাক্রম, which means taking turns.",
		"In many chambers a serial is a number on a paper list. Patients come hours early to be safe, reception answers the same call a hundred times, and the doctor walks through a crowd. We built Palakrom so that people can wait at home.",
		"It is not an emergency service and it gives no medical advice.",
	},
	DocsIntro: "Read sessions and the live queue, book serials and move the queue from your own website or call centre.",
}
