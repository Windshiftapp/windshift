package middleware

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const samlFormCookie = "__Host-windshift-saml"

// BindSAMLForm ties an HTTPS identity provider's return POST to the browser
// that started login. Only this short-lived cookie needs SameSite=None.
func BindSAMLForm(w http.ResponseWriter, slug, state string, destination *url.URL, ttl time.Duration) {
	if destination.Scheme != "https" || destination.Host == "" || destination.User != nil {
		return
	}
	origin := "https://" + strings.TrimSuffix(strings.ToLower(destination.Host), ":443")
	http.SetCookie(w, samlCookie(samlFormBinding(slug, state, origin), int(ttl.Seconds())))
}

func samlCookie(value string, maxAge int) *http.Cookie {
	return &http.Cookie{ // #nosec G124 -- SameSite=None is required for the IdP's cross-site POST. This secure host-only cookie binds one login and carries no session.
		Name: samlFormCookie, Value: value, MaxAge: maxAge,
		Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteNoneMode,
	}
}

func samlFormBinding(slug, state, origin string) string {
	digest := sha256.Sum256([]byte(slug + "\x00" + state + "\x00" + origin))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

// validateSAMLForm runs only for the registered assertion consumer. The
// handler still consumes the single-use state and validates the signed
// response against the original authentication request and provider.
func validateSAMLForm(w http.ResponseWriter, r *http.Request) bool {
	if r.Pattern != "POST /api/sso/{slug}/saml/acs" || r.Method != http.MethodPost || r.URL.RawQuery != "" {
		return false
	}
	cookie, err := r.Cookie(samlFormCookie)
	if err != nil {
		return false
	}
	origin := strings.ToLower(r.Header.Get("Origin"))
	if !strings.HasPrefix(origin, "https://") {
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	if err := r.ParseForm(); err != nil || len(r.PostForm["RelayState"]) != 1 || len(r.PostForm["SAMLResponse"]) != 1 {
		return false
	}
	state := r.PostForm.Get("RelayState")
	expected := samlFormBinding(r.PathValue("slug"), state, origin)
	if state == "" || r.PostForm.Get("SAMLResponse") == "" || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(expected)) != 1 {
		return false
	}
	http.SetCookie(w, samlCookie("", -1))
	return true
}
