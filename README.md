<p align="center"><img src="web/static/icon.svg" width="88" height="88" alt="Palakrom icon, a serial slip on an enamel sign"></p>

<h1 align="center">Palakrom: Doctor Appointment and Queue Management Software, Source Code in Go</h1>

<p align="center">Serial booking and a live waiting queue for doctor chambers and small clinics in Bangladesh, in Bangla and English. Patients see their number move on their phone and come when it is nearly their turn.</p>

![Queue desk of a running session with the called serial, waiting patients and expected times](docs/screenshots/queue-desk.jpg)

> Palakrom is not an emergency service and gives no medical advice. In an emergency call 999 or go to the nearest hospital.

## What it does

- Patients find a doctor by speciality and area, book a serial without an account and get the number and an expected time at once.
- A private link shows each patient the live queue. The booking can be moved or cancelled there.
- Reception books by phone number, checks people in, calls the next serial and takes the fee.
- A waiting room screen calls numbers with a chime and a spoken number. It never shows a name.
- The doctor sees the current patient with earlier visits, writes notes and prints a prescription on the own letterhead.
- When the doctor is late or a session is cancelled, all expected times move and a message to every booked patient is ready.
- The day ends with a cash count that is compared with the receipts.

Palakrom (পালাক্রম) is Bangla for taking turns.

## Screenshots

| | |
| --- | --- |
| ![Home page of the doctor serial booking system](docs/screenshots/home.jpg)<br>Home page | ![Today page with running sessions, waiting patients and open fees](docs/screenshots/dashboard.jpg)<br>Today at the clinic |
| ![Online booking page of a doctor with free sessions and expected times](docs/screenshots/booking.jpg)<br>Booking without an account | ![Waiting room TV screen that calls serial 9](docs/screenshots/tv.jpg)<br>Waiting room screen |
| ![Doctor screen with vitals, notes and prescription lines](docs/screenshots/room.jpg)<br>The doctor's room | ![Printed prescription with letterhead and Bangla advice](docs/screenshots/prescription.jpg)<br>Prescription on the letterhead |
| ![Cash page with receipts by method and the daily closing](docs/screenshots/cash.jpg)<br>Fees and daily closing | ![Reports with income by doctor and waiting time](docs/screenshots/reports.jpg)<br>Reports |
| ![Messages about a late doctor, ready to copy or open in WhatsApp](docs/screenshots/messages.jpg)<br>Messages to patients | ![Queue desk in Bangla](docs/screenshots/queue-bangla.jpg)<br>The queue desk in Bangla |

<p align="center"><img src="docs/screenshots/follow-mobile.jpg" width="320" alt="Live queue on a phone with the own serial, the serial with the doctor and the expected time"><br>The private link on a phone</p>

All people, phone numbers and medicines in the pictures are invented.

## How a session runs

1. The weekly schedule of a doctor creates the sessions for the next three weeks. Each has a chamber, a maximum of patients and the minutes planned for one patient.
2. Online, phone and walk-in bookings draw from one list. A serial number is given inside a database transaction and protected by a unique index, so two people never get the same number.
3. Reception marks people as arrived. **Call next** takes the lowest serial that is present. Somebody with priority goes first, and the reason is stored.
4. Someone who misses the call is skipped. When the patient is back, the serial goes in after the next two waiting people. The same rule applies to people who arrive after their number has passed.
5. The visit ends, the pace is recalculated and every open page moves.

### How the expected time is calculated

The planned minutes count like three visits. The last eight visits that were really finished in this session are added, and the average is the pace. One very long or very short visit is limited, so a forgotten click does not move the whole evening. Showing a report counts as half a visit. While the session runs, people who are booked but not present count half, because some of them do not come. A break or a delay moves the start. The result is an estimate, and the patient page says so.

## Modules

| Module | What is inside |
| --- | --- |
| Clinic and chambers | Public page, several chambers with area and address, languages, receipt text, consent text |
| Doctors | Profile, speciality, degrees as entered, new, follow-up and report fees, follow-up days, weekly schedule |
| Sessions | Week view, extra sessions, late start, breaks, holidays, cancellation, change of the maximum |
| Queue | Check in, walk-in, priority with a reason, call, call again, skip and return, in room, finished, did not come |
| Patients | Several family members under one phone number, visits, consent, access log, export as JSON, erase |
| Doctor's room | Vitals, complaint, findings, diagnosis, private notes, own lists of medicines, advice and tests, next visit |
| Prescription print | Letterhead or printed pad, four margins, footer line |
| Fees and cash | Discounts with a reason, cash, bKash, Nagad and card as labels, printed receipts, refunds, daily closing with difference |
| Messages | Booking, reminder, nearly your turn, late start, moved and cancelled. Copy, WhatsApp, email or your SMS gateway, with a delivery log |
| Reports | Income by doctor, new and follow-up visits, serials, waiting time, visit time, people who did not come, CSV export |

## Roles

| Role | Can do | Cannot do |
| --- | --- | --- |
| Clinic admin | Everything in the clinic: doctors, schedule, settings, logins, plan, reports, export and removal of patients. Can read notes, and each opening is logged | Write notes for a doctor |
| Doctor | Own queue, own patients, notes, prescriptions, own lists and own income | See the queue, notes or income of another doctor |
| Reception | Bookings, queue, contact data, fees, messages, daily closing | Open clinical notes or prescriptions, see income reports |
| Accounts | Money reports and cash closings | See patients or the queue |

The same rules are checked for pages, form posts, CSV files and the API.

## Public pages and business features

- Doctor search, clinic page, doctor page with booking, private patient link and waiting room screen
- Limits for bookings per connection and per phone number, and one serial per patient and session
- Switch between Bangla and English on public pages and for each user. A test checks that every text has a Bangla version
- Plans with limits for doctors, chambers, serials and logins, invoices, manual payment and optional Stripe Checkout
- Team invitations, API keys, activity log, support tickets, notifications, blog, contact form
- Administration for whoever runs the installation: users, workspaces, invoices, tickets, audit log
- Retention setting that erases patients a chosen number of months after their last visit. Amounts on receipts stay without a name

## Real time

The queue desk, the doctor's room, the waiting room screen and the patient link update through server-sent events. When a serial is called, the screen flashes and plays a chime. If the device has a Bangla or English voice, it also says the number. If the connection drops, the page says so and connects again.

## API

Create a key under **API keys**. Keys with the reception scope book and move the queue. Keys with the accounts scope read income only. Clinical notes are never part of the API.

```bash
curl -X POST http://localhost:8080/api/v1/bookings \
  -H "Authorization: Bearer $API_KEY" \
  -d '{"sitting_id": 12, "name": "Test Patient", "phone": "01700000099", "age": 34, "kind": "new", "consent": true}'
```

The answer has the serial number, the expected time and the private link. All endpoints and the signed SMS request are described at `/docs` in the app.

## Quick start

You need Go 1.27 or newer. No database server and no C compiler are needed.

```bash
git clone https://github.com/imranbru99/doctor-appointment-queue-source-code.git
cd doctor-appointment-queue-source-code
go run . -demo
```

Open http://localhost:8080. The demo has two clinics, six doctors, four weeks of history and a session that is running now.

| Login | Role |
| --- | --- |
| `owner@demo.test` | Clinic admin |
| `manager@demo.test` | Doctor |
| `editor@demo.test` | Reception |
| `viewer@demo.test` | Accounts |
| `admin@demo.test` | Platform administrator |
| `support@demo.test` | Support desk |

The password for all is `demo-pass-2026`. Do not use `-demo` on a public server.

## Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

- Put a reverse proxy with HTTPS in front of the app and set `TRUST_PROXY=true` only then. Turn off response buffering for the live pages.
- Set `BASE_URL` to the public address, because it is part of the links in messages.
- Back up the data folder. It holds the SQLite database and the key that protects stored secrets.
- Email needs the `SMTP_*` values. Card payment of plans needs the `STRIPE_*` values.
- An SMS gateway is entered by each clinic under **Clinic**. The app sends signed JSON to that address, and a small bridge passes it to your provider.

## Technology

Go standard library for HTTP and templates, SQLite through a driver written in Go, server-sent events, plain CSS and a little JavaScript. There is no build step for the front end, and the finished program is one file with templates and styles inside.

```text
main.go                 start, flags, embedded web folder
internal/app            clinics, sessions, queue, fees, visits, messages, reports, API, both languages
internal/platform       accounts, workspaces, roles, plans, billing, support, administration
web/templates           pages
web/static              styles, scripts, icon
docs/screenshots        pictures in this file
```

## Tests

```bash
go vet ./...
go test ./...
```

The tests cover the expected time, the order of the queue, fees, 70 bookings at the same moment for 30 places, simultaneous calls, payments, refunds and closings, role checks on each page, form, CSV and API route, isolation between clinics and doctors, the SMS adapter against a local test server, erasing and retention, and every booking and session state in both languages.

## Known limits

- The expected time is an estimate. It cannot know that the next visit will be long.
- The spoken number depends on the device. Many TVs and computers have no Bangla voice. The chime works without one, after one click on the sound button.
- Documentation, administration pages, API key page and activity log are in English only. So are notifications about support tickets.
- Times are in Asia/Dhaka only, and amounts are in taka.
- bKash, Nagad and card at the desk are labels on a receipt. The app does not talk to these services.
- Prescriptions are text. There is no drug database, no dose check and no interaction check.
- SMS needs your own gateway or bridge. Only a local test server was used for testing, no real provider.
- The Docker files, Stripe and a live mail server were not run in the release checks. Test them with your own accounts before launch.
- One server process for one database. SQLite suits clinics and small groups, not a cluster of servers.
- The terms, privacy and consent texts are starting points. Have them and your retention time reviewed for the law that applies to you.

## License

[MIT](LICENSE)

## 🤝 Let's Connect & Collaborate

I am open to **Senior Remote Full-Stack Roles**, **AI Platform Architecture Contracts**, and **Enterprise Technical Advisory**.

- **Timezone:** UTC+6 (Dhaka / Rangpur, Bangladesh) — Flexible overlap with US, UK, and European business hours.
- **Delivery Mode:** Async-ready, Slack, Discord, Jira, GitHub, and production-first accountability.

| Channel | Address / Handle | Quick Action |
| --- | --- | --- |
| 🌐 **Primary Portfolio** | [imrandev.bd](https://imrandev.bd) | [Visit Site ↗](https://imrandev.bd) |
| 📝 **Contact Page** | [imrandev.bd/contact](https://imrandev.bd/contact) | [Start a Project ↗](https://imrandev.bd/contact) |
| 📦 **Packagist Packages** | [packagist.org/packages/imrandevbd/](https://packagist.org/packages/imrandevbd/) | [View Packages ↗](https://packagist.org/packages/imrandevbd/) |
| 💼 **LinkedIn Profile** | [linkedin.com/in/imranbru99](https://www.linkedin.com/in/imranbru99) | [Connect ↗](https://www.linkedin.com/in/imranbru99) |
| 🐙 **GitHub Profile** | [github.com/imranbru99](https://github.com/imranbru99) | [Follow ↗](https://github.com/imranbru99) |
| 💬 **WhatsApp Direct** | +880 1576-918420 | [Chat Now ↗](https://wa.me/8801576918420) |
| 📧 **Direct Email** | me@imrandev.bd | [Send Email ↗](mailto:me@imrandev.bd) |
| 🐦 **X (Twitter)** | [@imrandev_bd](https://x.com/imrandev_bd) | [Follow ↗](https://x.com/imrandev_bd) |
| 📺 **YouTube Tech** | [@ImranDevBD](https://www.youtube.com/@ImranDevBD) | [Subscribe ↗](https://www.youtube.com/@ImranDevBD) |
