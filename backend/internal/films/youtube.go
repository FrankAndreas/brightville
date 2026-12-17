package films

import (
	"strings"

	"github.com/frankandreas/brightville/backend-go/internal/pytext"
)

var hosts = map[string]bool{
	"youtube.com": true, "www.youtube.com": true, "m.youtube.com": true, "music.youtube.com": true,
	"youtube-nocookie.com": true, "www.youtube-nocookie.com": true,
}

var paths = []string{"/shorts/", "/embed/", "/live/", "/v/"}

// YoutubeID is the film in a YouTube link of any common form (films.youtube_id); false for anything else. It reads the
// link as Python's urllib does (urlparse, parse_qs), as far as it matters for what a YouTube link can be. A link Python
// refuses to read at all (an exception there, so a 500) is none here.
func YoutubeID(link string) (string, bool) {
	text := pytext.Strip(link)
	if text == "" {
		return "", false
	}
	if !strings.Contains(text, "://") {
		text = "https://" + text
	}
	u, ok := parse(text)
	if !ok || u.scheme != "http" && u.scheme != "https" {
		return "", false
	}
	host := hostname(u.netloc)
	found := ""
	switch {
	case host == "youtu.be":
		found, _, _ = strings.Cut(strings.Trim(u.path, "/"), "/")
	case hosts[host]:
		if u.path == "/watch" {
			found = queryValue(u.query, "v")
		} else {
			for _, prefix := range paths {
				if strings.HasPrefix(u.path, prefix) {
					found, _, _ = strings.Cut(u.path[len(prefix):], "/")
				}
			}
		}
	}
	if !isID(found) {
		return "", false
	}
	return found, true
}

// isID is Python's re.match(r"^[A-Za-z0-9_-]{11}$"): its $ also matches before a newline at the end.
func isID(s string) bool {
	s = strings.TrimSuffix(s, "\n")
	if len(s) != 11 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

// A parsed link: the parts of urllib.parse.urlparse that are used.
type parsed struct{ scheme, netloc, path, query string }

const schemeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+-."

// parse is urlparse (urlsplit, then the ;params taken off the path); false where Python raises ValueError.
func parse(url string) (parsed, bool) {
	var u parsed
	// What the WHATWG standard calls C0 control or space is dropped at the start, tabs and line breaks everywhere
	url = strings.TrimLeftFunc(url, func(r rune) bool { return r <= 0x20 })
	url = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(url)
	if i := strings.IndexByte(url, ':'); i > 0 && isASCIILetter(url[0]) && strings.Trim(url[:i], schemeChars) == "" {
		u.scheme, url = strings.ToLower(url[:i]), url[i+1:]
	}
	if strings.HasPrefix(url, "//") {
		end := len(url)
		for _, c := range "/?#" {
			if i := strings.IndexRune(url[2:], c); i >= 0 && i+2 < end {
				end = i + 2
			}
		}
		u.netloc, url = url[2:end], url[end:]
	}
	if i := strings.IndexByte(url, '#'); i >= 0 {
		url = url[:i]
	}
	if i := strings.IndexByte(url, '?'); i >= 0 {
		url, u.query = url[:i], url[i+1:]
	}
	// A bracket must hold an IP address, and a bracket is only for that (3.14's urlsplit); ValueError for all else.
	// Whatever is in front of the host stays unread by anything here, so these are all refused alike.
	if strings.ContainsAny(u.netloc, "[]") {
		return u, false
	}
	if hasOutsider(u.netloc) {
		return u, false
	}
	// ;params of the last segment
	if strings.Contains(url, ";") {
		from := strings.LastIndex(url, "/")
		if from < 0 {
			from = 0
		}
		if i := strings.IndexByte(url[from:], ';'); i >= 0 {
			url = url[:from+i]
		}
	}
	u.path = url
	return u, true
}

// outsiders are the characters whose NFKC form holds "/", "?", "#", "@" or ":" (made from Python's unicodedata): a link
// with one in its host part is one Python refuses (urllib's _checknetloc).
const outsiders = "\u2047\u2048\u2049\u2100\u2101\u2105\u2106\u2a74\ufe13\ufe16\ufe55\ufe56\ufe5f\ufe6b\uff03\uff0f\uff1a\uff1f\uff20"

func hasOutsider(netloc string) bool { return strings.ContainsAny(netloc, outsiders) }

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// hostname is ParseResult.hostname: after the last "@", before the first ":", lower case ("" for none).
func hostname(netloc string) string {
	if i := strings.LastIndex(netloc, "@"); i >= 0 {
		netloc = netloc[i+1:]
	}
	host, _, _ := strings.Cut(netloc, ":")
	return lower(host)
}

// lower is Python's lower() as far as it can make an ASCII name: the Kelvin sign is a k there.
func lower(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			r += 'a' - 'A'
		case r == '\u212a':
			r = 'k'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// queryValue is parse_qs(query).get(name)[0] (blank values are left out), "" for none.
func queryValue(query, name string) string {
	for _, field := range strings.Split(query, "&") {
		if field == "" {
			continue
		}
		key, value, ok := strings.Cut(field, "=")
		if !ok || value == "" {
			continue
		}
		if unquote(strings.ReplaceAll(key, "+", " ")) == name {
			return unquote(strings.ReplaceAll(value, "+", " "))
		}
	}
	return ""
}

// unquote is urllib.parse.unquote: %XX is the byte, a % without two hex digits stays; bytes that aren't UTF-8 become U+FFFD.
func unquote(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && hexValue(s[i+1]) >= 0 && hexValue(s[i+2]) >= 0 {
			out = append(out, byte(hexValue(s[i+1])<<4|hexValue(s[i+2])))
			i += 2
			continue
		}
		out = append(out, s[i])
	}
	return strings.ToValidUTF8(string(out), "\ufffd")
}

func hexValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}
