package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/imranbru99/doctor-appointment-queue-source-code/internal/platform"
)

// phrases collects every English text that a person can meet in the interface:
// fixed texts and t calls in templates, and messages in the Go code.
// Developer documentation and platform administration stay in English.
func phrases(t *testing.T) []string {
	t.Helper()
	all := map[string]bool{}
	keep := func(s string) string { all[s] = true; return s }
	files, _ := filepath.Glob("../../web/templates/*.html")
	call := regexp.MustCompile(`[({| ]t "([^"]+)"`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src, name := string(b), filepath.Base(f)
		if strings.HasPrefix(name, "admin_") || name == "docs.html" || name == "apikeys.html" || name == "status.html" || name == "activity.html" {
			continue
		}
		if name == "_app.html" {
			src = src[strings.Index(src, `{{define "who"}}`):]
		}
		platform.Localize(src, keep)
		for _, m := range call.FindAllStringSubmatch(src, -1) {
			keep(m[1])
		}
	}
	for _, dir := range []string{".", "../platform"} {
		set := token.NewFileSet()
		gofiles, _ := filepath.Glob(dir + "/*.go")
		for _, f := range gofiles {
			if strings.HasSuffix(f, "_test.go") || strings.HasSuffix(f, "admin.go") || strings.HasSuffix(f, "seed.go") || strings.HasSuffix(f, "api.go") {
				continue
			}
			p, err := parser.ParseFile(set, f, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			ast.Inspect(p, func(n ast.Node) bool {
				if kv, ok := n.(*ast.KeyValueExpr); ok {
					if k, ok := kv.Key.(*ast.BasicLit); ok && k.Value == `"Title"` {
						if v, ok := kv.Value.(*ast.BasicLit); ok && v.Value != `""` {
							s, _ := strconv.Unquote(v.Value)
							keep(s)
						}
					}
				}
				c, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				name, arg := "", -1
				switch fn := c.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				switch name {
				case "no", "UserError", "T":
					arg = 0
				case "bad", "say", "Go", "Fail":
					arg = 1
				case "errorPage":
					arg = 2
				}
				if arg >= 0 && arg < len(c.Args) {
					if l, ok := c.Args[arg].(*ast.BasicLit); ok && l.Kind == token.STRING && l.Value != `""` {
						s, _ := strconv.Unquote(l.Value)
						keep(s)
					}
				}
				return true
			})
		}
	}
	b := Brand
	for _, x := range append([]string{b.Tagline, b.Description, "Page not found", "Not allowed", "Unable to continue", "Something went wrong"}, b.About...) {
		keep(x)
	}
	for _, m := range []map[string]string{statusName, kindName, openedName, texts, b.Roles} {
		for _, v := range m {
			keep(v)
		}
	}
	for _, x := range specialities {
		keep(x)
	}
	for _, x := range b.Features {
		keep(x.Title)
		keep(x.Text)
	}
	for _, x := range slices.Concat(b.FAQ, b.RoleInfo, b.Privacy) {
		keep(x.Q)
		keep(x.A)
	}
	for _, p := range b.Plans {
		keep(p.Name)
		keep(p.Blurb)
		for _, x := range p.Perks {
			keep(x)
		}
	}
	for _, x := range b.Nav {
		keep(x.Label)
	}
	s, _, _ := clinicFor(t)
	for _, r := range s.a.Resources {
		for _, x := range []string{r.Title, r.Desc, "New " + r.Singular, "All " + strings.ToLower(r.Title), "Edit " + r.Singular} {
			keep(x)
		}
		for _, f := range r.Fields {
			keep(f.Label)
			if f.Help != "" {
				keep(f.Help)
			}
		}
	}
	for _, x := range []string{"Prescription", "Payment received. Your plan is active.", "Serials", "Pending", "Paid", "Void", "Open", "Answered", "Closed", "Low", "Normal", "High"} {
		keep(x)
	}
	return slices.Sorted(maps.Keys(all))
}

// same lists texts that are written alike in both languages.
var same = map[string]bool{"English": true, "WhatsApp": true, "https://": true, "BP": true, "admin@demo.test, support@demo.test, owner@demo.test, manager@demo.test, editor@demo.test, viewer@demo.test": true}

func TestEveryPhraseHasBangla(t *testing.T) {
	letters := regexp.MustCompile(`[\x{0980}-\x{09F1}]`)
	verb := regexp.MustCompile(`%(\[\d+\])?[sd]`)
	missing := []string{}
	for _, p := range phrases(t) {
		if same[p] || !regexp.MustCompile(`[A-Za-z]{2}`).MatchString(regexp.MustCompile(`%s|&[a-z]+;`).ReplaceAllString(p, "")) || letters.MatchString(p) {
			continue
		}
		v := bangla[p]
		if !letters.MatchString(v) {
			missing = append(missing, p)
			continue
		}
		if len(verb.FindAllString(p, -1)) != len(verb.FindAllString(v, -1)) {
			t.Errorf("%q has other values in Bangla: %q", p, v)
		}
	}
	if len(missing) > 0 {
		if os.Getenv("MISSING") != "" {
			_ = os.WriteFile(os.Getenv("MISSING"), []byte(strings.Join(missing, "\n")), 0o600)
		}
		t.Errorf("%d phrases have no Bangla text, the first: %q", len(missing), missing[:min(5, len(missing))])
	}
}

func TestBanglaNumbersAndTimes(t *testing.T) {
	for got, want := range map[string]string{
		clock("bn", 18*60+30):             "সন্ধ্যা ৬:৩০",
		clock("bn", 21*60+5):              "রাত ৯:০৫",
		clock("en", 0):                    "12:00 am",
		clock("en", 12*60):                "12:00 pm",
		dayName("bn", "2027-01-01"):       "শুক্রবার, ১ জানুয়ারি",
		dayName("en", "2027-01-01"):       "Friday, 1 January",
		cash("bn", int64(12345600)):       "৳১,২৩,৪৫৬",
		say("bn", "%s min", int64(45)):    "৪৫ মিনিট",
		say("en", "%s min ago", int64(3)): "3 min ago",
	} {
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	for in, want := range map[string]string{"+880 1700-000123": "01700000123", "০১৭০০০০০১২৩": "01700000123", "8801700000123": "01700000123"} {
		if p, ok := phone(in); !ok || p != want {
			t.Errorf("%s became %s %v", in, p, ok)
		}
	}
	for _, in := range []string{"", "0170000012", "01200000123", "021234567"} {
		if _, ok := phone(in); ok {
			t.Errorf("%q was accepted as a mobile number", in)
		}
	}
}
