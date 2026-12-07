package wechat

import (
	"context"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

var (
	wechatNameHeading = regexp.MustCompile(`(?is)<h2\b[^>]*\bclass\s*=\s*["'][^"']*\bweui_msg_title\b[^"']*["'][^>]*>\s*([^<]+)</h2\s*>`)
	wechatAppAvatar   = regexp.MustCompile(`\bheadimg_url\s*=\s*(?:"[^"\s]+"|'[^'\s]+')`)
)

func LookupMiniProgramNames(ctx context.Context, ids []string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	client := &http.Client{
		Timeout: 4 * time.Second,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	tasks := make(chan string, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if reWxId.MatchString(id) && !seen[id] {
			seen[id] = true
			tasks <- id
		}
	}
	close(tasks)

	names := make(map[string]string)
	var mu sync.Mutex
	var workers sync.WaitGroup
	for range min(4, len(seen)) {
		workers.Go(func() {
			for id := range tasks {
				if ctx.Err() != nil {
					return
				}
				if name := lookupMiniProgramName(ctx, client, id); name != "" {
					mu.Lock()
					names[id] = name
					mu.Unlock()
				}
			}
		})
	}
	workers.Wait()
	return names
}

func lookupMiniProgramName(ctx context.Context, client *http.Client, id string) string {
	query := url.Values{"type": {"upgrade"}, "upgradetype": {"3"}, "appid": {id}}
	endpoint := "https://mp.weixin.qq.com/mp/waerrpage?" + query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return ""
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	response, err := client.Do(request)
	if err != nil {
		return ""
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return ""
	}
	page, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil || !wechatAppAvatar.Match(page) {
		return ""
	}
	match := wechatNameHeading.FindSubmatch(page)
	if len(match) == 0 {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(string(match[1])))
}
