package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"

	"github.com/frankandreas/brightville/backend-go/internal/apierr"
	"github.com/frankandreas/brightville/backend-go/internal/memtrim"
)

// UploadsAtOnce is how many paintings may arrive at once: each needs some 30 MB while it is read and checked, so more
// than this many together could pass the container's memory limit. Others wait their turn (nginx gives a request 30 s).
const UploadsAtOnce = 2

// edge is what main.py puts around the routes, from the outside in as Starlette runs it (the middleware added last is the
// outermost): the painting uploads in turn, the refusal of everything through the tunnel, and, when ALLOWED_HOSTS is set,
// the host names.
func edge(routes http.Handler, hosts []string) (http.Handler, error) {
	handler := routes
	if len(hosts) > 0 {
		var err error
		handler, err = TrustedHosts(append(hosts[:len(hosts):len(hosts)], "localhost", "127.0.0.1", "backend"), handler)
		if err != nil {
			return nil, err
		}
	}
	return UploadGate(UploadsAtOnce, HomeOnly(handler)), nil
}

// HomeOnly refuses every request that carries Cf-Connecting-Ip (also an empty one): Cloudflare sets it on everything
// through the tunnel, and the game is for the home network only.
func HomeOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, through := r.Header["Cf-Connecting-Ip"]; through {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"detail":{"code":"home_only"}}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// UploadGate holds a painting's upload (PUT /api/paintings/...) until fewer than limit others are being read, before its
// body is read. A request that hangs up while it waits leaves the queue.
func UploadGate(limit int, next http.Handler) http.Handler {
	turns := make(chan struct{}, limit)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || !strings.HasPrefix(r.URL.Path, "/api/paintings/") {
			next.ServeHTTP(w, r)
			return
		}
		select {
		case turns <- struct{}{}:
			defer func() { <-turns }()
		case <-r.Context().Done():
			return
		}
		// The text and pictures of this request are garbage soon after, also when it is refused before the handler
		// (413, 422); give the memory back once it is out
		defer memtrim.Soon()
		next.ServeHTTP(w, r)
	})
}

// hostHeader is Starlette's parse_host_header: the characters a host may have, with the port after it, and brackets
// around an IP literal.
var hostHeader = regexp.MustCompile(
	`(?i)^(?P<host>[a-z0-9._~%!$&'()*+,;=-]+|\[(?:(?P<ipv6>[a-f0-9]*:[a-f0-9.:]+)|(?-i:v)[a-f0-9]+\.[a-z0-9._~!$&'()*+,;=:-]+)\])(?::(?P<port>[0-9]+))?$`)

// parseHost is the host of a Host header, as sent (with brackets for IPv6); false for one Starlette refuses.
func parseHost(header string) (string, bool) {
	match := hostHeader.FindStringSubmatch(header)
	if match == nil {
		return "", false
	}
	if v6 := match[hostHeader.SubexpIndex("ipv6")]; v6 != "" {
		if addr, err := netip.ParseAddr(v6); err != nil || !(addr.Is6() || addr.Is4In6()) {
			return "", false
		}
	}
	return match[hostHeader.SubexpIndex("host")], true
}

// TrustedHosts lets only requests through whose Host is one of the names (Starlette's TrustedHostMiddleware): any other
// gets 400 "Invalid host header", and a name that is a listed "www." one without it a redirect to that. A name may be "*"
// (any) or "*.example.com".
func TrustedHosts(allowed []string, next http.Handler) (http.Handler, error) {
	patterns := make([]string, len(allowed))
	allowAny := false
	for i, pattern := range allowed {
		if strings.Contains(pattern[min(1, len(pattern)):], "*") || strings.HasPrefix(pattern, "*") && pattern != "*" &&
			!strings.HasPrefix(pattern, "*.") {
			return nil, fmt.Errorf("ALLOWED_HOSTS: %q: Domain wildcard patterns must be like '*.example.com'.", pattern)
		}
		allowAny = allowAny || pattern == "*"
		patterns[i] = strings.ToLower(pattern)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if allowAny {
			next.ServeHTTP(w, r)
			return
		}
		host, ok := parseHost(r.Host)
		if !ok {
			invalidHost(w)
			return
		}
		host = strings.ToLower(host)
		wwwRedirect := false
		for _, pattern := range patterns {
			if host == pattern || strings.HasPrefix(pattern, "*") && strings.HasSuffix(host, pattern[1:]) {
				next.ServeHTTP(w, r)
				return
			}
			if "www."+host == pattern {
				wwwRedirect = true
			}
		}
		if wwwRedirect {
			redirect(w, "http://www."+r.Host+r.URL.EscapedPath(), r.URL.RawQuery)
			return
		}
		invalidHost(w)
	}), nil
}

func invalidHost(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	_, _ = w.Write([]byte("Invalid host header"))
}

// redirect is Starlette's RedirectResponse: 307, the address as it is.
func redirect(w http.ResponseWriter, to, query string) {
	if query != "" {
		to += "?" + query
	}
	w.Header().Set("Location", to)
	w.WriteHeader(http.StatusTemporaryRedirect)
}

// unrouted answers what no route of mux takes as FastAPI does, not in the mux's plain text: 404 and 405 as
// {"detail": "..."}, and a slash too many or too few as a redirect to the route that has it (redirect_slashes). FastAPI's
// GET routes don't take HEAD, which the mux would let them.
func unrouted(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isClean(r.URL.EscapedPath()) {
			// The mux would redirect to the cleaner path
			notRouted(w, http.StatusNotFound)
			return
		}
		handler, pattern := mux.Handler(r)
		if pattern != "" && !(r.Method == http.MethodHead && strings.HasPrefix(pattern, "GET ")) {
			mux.ServeHTTP(w, r)
			return
		}
		if to, found := withOrWithoutSlash(mux, r); found {
			redirect(w, "http://"+r.Host+to, r.URL.RawQuery)
			return
		}
		// The mux's own answer tells which of the two it is, and the methods there are
		own := &discarded{header: http.Header{}, status: http.StatusMethodNotAllowed}
		if pattern == "" {
			handler.ServeHTTP(own, r)
		} else {
			own.header.Set("Allow", http.MethodGet)
		}
		if allow := own.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", strings.Replace(allow, "GET, HEAD", "GET", 1))
		}
		notRouted(w, own.status)
	})
}

// withOrWithoutSlash is the path of a route that takes this one with its last slash taken off, or put on (not for "/"),
// whatever the method.
func withOrWithoutSlash(mux *http.ServeMux, r *http.Request) (string, bool) {
	p := r.URL.Path
	if p == "/" {
		return "", false
	}
	if strings.HasSuffix(p, "/") {
		p = strings.TrimRight(p, "/")
	} else {
		p += "/"
	}
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		probe := r.Clone(r.Context())
		probe.Method = method
		probe.URL = &url.URL{Path: p}
		if _, pattern := mux.Handler(probe); pattern != "" {
			return (&url.URL{Path: p}).EscapedPath(), true
		}
	}
	return "", false
}

func notRouted(w http.ResponseWriter, status int) {
	body, _ := json.Marshal(apierr.Plain(status))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// isClean tells whether the mux takes the path as it is: no "//", "." or ".." in it.
func isClean(p string) bool {
	return strings.TrimSuffix(p, "/") == strings.TrimSuffix(path.Clean("/"+p), "/")
}

// discarded is an answer nobody gets: only its status and headers are kept.
type discarded struct {
	header http.Header
	status int
}

func (d *discarded) Header() http.Header         { return d.header }
func (d *discarded) Write(b []byte) (int, error) { return len(b), nil }
func (d *discarded) WriteHeader(status int)      { d.status = status }
