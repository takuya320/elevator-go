package server_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"

	"elevator-go/internal/interface/http/server"
)

func TestCORS(t *testing.T) {
	type want struct {
		Status       int
		AllowOrigin  string
		AllowMethods string
		AllowHeaders string
		ReachedNext  bool
	}
	const methods = "GET, POST, PATCH, DELETE, OPTIONS"
	cases := []struct {
		name    string
		allowed []string
		method  string
		headers map[string]string
		want    want
	}{
		{
			name:   "disabled: no CORS headers at all",
			method: http.MethodGet, headers: map[string]string{"Origin": "http://a.test"},
			want: want{Status: http.StatusOK, ReachedNext: true},
		},
		{
			name: "listed origin is echoed", allowed: []string{"http://a.test", "http://b.test"},
			method: http.MethodGet, headers: map[string]string{"Origin": "http://b.test"},
			want: want{Status: http.StatusOK, AllowOrigin: "http://b.test", ReachedNext: true},
		},
		{
			name: "unlisted origin gets no ACAO", allowed: []string{"http://a.test"},
			method: http.MethodGet, headers: map[string]string{"Origin": "http://evil.test"},
			want: want{Status: http.StatusOK, ReachedNext: true},
		},
		{
			name: "wildcard allows any origin", allowed: []string{"*"},
			method: http.MethodGet, headers: map[string]string{"Origin": "http://any.test"},
			want: want{Status: http.StatusOK, AllowOrigin: "*", ReachedNext: true},
		},
		{
			name: "request without Origin is untouched", allowed: []string{"http://a.test"},
			method: http.MethodGet,
			want:   want{Status: http.StatusOK, ReachedNext: true},
		},
		{
			name: "preflight from listed origin is answered here", allowed: []string{"http://a.test"},
			method: http.MethodOptions,
			headers: map[string]string{
				"Origin":                         "http://a.test",
				"Access-Control-Request-Method":  "PATCH",
				"Access-Control-Request-Headers": "content-type",
			},
			want: want{
				Status: http.StatusNoContent, AllowOrigin: "http://a.test",
				AllowMethods: methods, AllowHeaders: "content-type",
			},
		},
		{
			// 拒否 Origin の preflight を 204 で吸うと、ACAO の無い成功応答になってしまう。
			name: "preflight from unlisted origin falls through", allowed: []string{"http://a.test"},
			method: http.MethodOptions,
			headers: map[string]string{
				"Origin":                        "http://evil.test",
				"Access-Control-Request-Method": "PATCH",
			},
			want: want{Status: http.StatusOK, ReachedNext: true},
		},
		{
			name: "plain OPTIONS is not treated as preflight", allowed: []string{"http://a.test"},
			method: http.MethodOptions, headers: map[string]string{"Origin": "http://a.test"},
			want: want{Status: http.StatusOK, AllowOrigin: "http://a.test", ReachedNext: true},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reached := false
			h := server.CORS(c.allowed)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				reached = true
				w.WriteHeader(http.StatusOK)
			}))
			req := httptest.NewRequest(c.method, "/elevators", nil)
			for k, v := range c.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			got := want{
				Status:       rec.Code,
				AllowOrigin:  rec.Header().Get("Access-Control-Allow-Origin"),
				AllowMethods: rec.Header().Get("Access-Control-Allow-Methods"),
				AllowHeaders: rec.Header().Get("Access-Control-Allow-Headers"),
				ReachedNext:  reached,
			}
			if diff := cmp.Diff(c.want, got); diff != "" {
				t.Errorf("mismatch (-want +got):\n%s", diff)
			}
		})
	}
}
