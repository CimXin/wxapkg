package wechat

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type nameLookupTransport func(*http.Request) (*http.Response, error)

func (f nameLookupTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestLookupMiniProgramName(t *testing.T) {
	const id = "wx0000000000000001"
	for _, tc := range []struct {
		name, body, want string
		status           int
	}{
		{"program", `<h2 class="weui_msg_title">示例 &amp; 测试</h2><script>var headimg_url = "https://example.com/avatar"</script>`, "示例 & 测试", http.StatusOK},
		{"generic page", `<h2 class="weui_msg_title">请升级微信</h2><script>var headimg_url = ""</script>`, "", http.StatusOK},
		{"unavailable", `<h2 class="weui_msg_title">示例</h2>`, "", http.StatusServiceUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: nameLookupTransport(func(req *http.Request) (*http.Response, error) {
				if req.Method != http.MethodGet || req.URL.Host != "mp.weixin.qq.com" || req.URL.Path != "/mp/waerrpage" || req.URL.Query().Get("appid") != id {
					t.Fatalf("unexpected lookup request %s %s", req.Method, req.URL)
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			if got := lookupMiniProgramName(context.Background(), client, id); got != tc.want {
				t.Errorf("lookup returned %q, want %q", got, tc.want)
			}
		})
	}
}
