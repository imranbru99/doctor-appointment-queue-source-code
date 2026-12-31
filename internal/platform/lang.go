package platform

import (
	"html/template"
	"regexp"
	"strings"
	"time"
)

// Langs are the languages of the interface. English texts are the keys of the dictionary.
var Langs = map[string]bool{"en": true, "bn": true}

// Zone is the clock used on every page.
var Zone = time.FixedZone("Asia/Dhaka", 6*3600)

// Translate finds a phrase in another language and returns it unchanged when there is none.
var Translate = func(lang, phrase string) string { return phrase }

// LangFuncs returns the template functions that depend on the language.
var LangFuncs = func(lang string) template.FuncMap { return template.FuncMap{} }

// T translates a phrase for the current reader.
func (c *Ctx) T(phrase string) string { return Translate(c.Lang, phrase) }

var (
	hasWord  = regexp.MustCompile(`[A-Za-z]`)
	attrText = regexp.MustCompile(`(\s(?:placeholder|aria-label|title|alt|data-confirm|label)=")([^"{]*[A-Za-z][^"{]*)(")`)
)

// Localize translates the fixed texts of a template before it is parsed: text
// between tags and a few attributes. Template actions and data are not touched.
func Localize(src string, tr func(string) string) string {
	var b strings.Builder
	i, skip := 0, ""
	for i < len(src) {
		switch {
		case strings.HasPrefix(src[i:], "{{"):
			n := strings.Index(src[i:], "}}")
			if n < 0 {
				b.WriteString(src[i:])
				return b.String()
			}
			b.WriteString(src[i : i+n+2])
			i += n + 2
		case src[i] == '<':
			n := tagEnd(src, i)
			tag := src[i:n]
			for _, s := range []string{"pre", "code", "script", "style"} {
				if skip == "" && (strings.HasPrefix(tag, "<"+s+">") || strings.HasPrefix(tag, "<"+s+" ")) && !strings.HasSuffix(tag, "/>") {
					skip = s
				} else if tag == "</"+s+">" && skip == s {
					skip = ""
				}
			}
			b.WriteString(attrText.ReplaceAllStringFunc(tag, func(m string) string {
				p := attrText.FindStringSubmatch(m)
				return p[1] + tr(p[2]) + p[3]
			}))
			i = n
		default:
			n := i
			for n < len(src) && src[n] != '<' && !strings.HasPrefix(src[n:], "{{") {
				n++
			}
			text := src[i:n]
			if core := strings.TrimSpace(text); skip == "" && hasWord.MatchString(core) {
				at := strings.Index(text, core)
				text = text[:at] + tr(core) + text[at+len(core):]
			}
			b.WriteString(text)
			i = n
		}
	}
	return b.String()
}

// tagEnd finds the end of a tag, passing over template actions inside it.
func tagEnd(s string, i int) int {
	for i < len(s) {
		if strings.HasPrefix(s[i:], "{{") {
			if n := strings.Index(s[i:], "}}"); n >= 0 {
				i += n + 2
				continue
			}
		}
		if s[i] == '>' {
			return i + 1
		}
		i++
	}
	return len(s)
}
