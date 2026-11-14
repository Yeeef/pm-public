package launch

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewerComparesVersionsAndAPreReleaseWithItsRelease(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"0.5.0", "0.4.0", true}, {"0.10.0", "0.9.1", true}, {"0.4.0", "0.4.0", false}, {"0.3.9", "0.4.0", false},
		{"0.4.0", "0.4.0-rc.1", true}, {"0.4.0-rc.2", "0.4.0", false}, {"0.4.1", "0.5.0-rc.1", false},
		{"x", "0.4.0", false}, {"0.5.0", "dev", false},
	} {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// A request with no token reads Yeeef/pm-public, where releases from it on are; a request with a token reads Yeeef/pm,
// private, which alone holds the releases from before pm-public: an old pin downloads through the token path.
func TestNoTokenReadsPmPublicAndATokenReadsPm(t *testing.T) {
	t.Setenv("PM_RELEASE_API", "")
	t.Setenv("PM_RELEASE_URL", "")
	for _, c := range []struct{ got, want string }{
		{releaseURL(), "https://github.com/Yeeef/pm-public/releases/download"},
		{apiURL(""), "https://api.github.com/repos/Yeeef/pm-public"},
		{apiURL("tok"), "https://api.github.com/repos/Yeeef/pm"},
	} {
		if c.got != c.want {
			t.Errorf("%s, want %s", c.got, c.want)
		}
	}

	// pm-public has no release yet (an anonymous 404): the token's answer is the latest
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		asked = append(asked, req.URL.Path+" "+req.Header.Get("Authorization"))
		if req.URL.Path != "/api/releases/latest" || req.Header.Get("Authorization") != "Bearer tok" {
			http.NotFound(w, req)
			return
		}
		fmt.Fprint(w, `{"tag_name": "pm-v0.16.5", "html_url": "https://github.com/Yeeef/pm/releases/tag/pm-v0.16.5"}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PM_RELEASE_API", srv.URL+"/api")
	t.Setenv("GH_TOKEN", "tok")
	r, err := Latest()
	// the notes link is pm-public's, never the Yeeef/pm page the token's answer names
	if err != nil || r != (Release{"0.16.5", "https://github.com/Yeeef/pm-public/releases/tag/pm-v0.16.5"}) {
		t.Fatalf("%+v %v", r, err)
	}
	if got := strings.Join(asked, "\n"); got != "/api/releases/latest \n/api/releases/latest Bearer tok" {
		t.Fatalf("requests:\n%s", got)
	}
}
