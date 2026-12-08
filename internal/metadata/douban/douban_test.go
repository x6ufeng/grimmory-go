package douban

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

const sampleSearchHTML = `<!doctype html><html><body><script>
window.__DATA__ = {"items":[{"title":"三体","url":"https://book.douban.com/subject/2567698/","cover_url":"http://img.doubanio.com/s.jpg","abstract":"刘慈欣 / 重庆出版社 / 2008-1 / 23.00元","rating":{"value":8.9}}]};
</script></body></html>`

const sampleDetailHTML = `<!doctype html><html><body>
<div id="wrapper"><h1>三体</h1></div>
<div id="mainpic"><img src="http://img.doubanio.com/l.jpg"/></div>
<div id="info">
  <span class="pl">作者:</span> <a href="/a">刘慈欣</a><br/>
  <span class="pl">出版社:</span> 重庆出版社<br/>
  <span class="pl">出版年:</span> 2008-1<br/>
  <span class="pl">页数:</span> 302<br/>
  <span class="pl">ISBN:</span> 9787536692930<br/>
  <span class="pl">丛书:</span> <a href="/s">地球往事</a><br/>
</div>
<div id="link-report"><div class="intro"><p>文化大革命如火如荼进行的同时，军方探寻外星文明的绝秘计划“红岸工程”取得了突破性进展。</p></div></div>
<strong class="rating_num">8.9</strong>
<span property="v:votes">520000</span>
<div id="db-tags-section"><a class="tag">科幻</a><a class="tag">刘慈欣</a></div>
</body></html>`

func TestParseSearchAndDetailHTML(t *testing.T) {
	hits := ParseSearchHTML([]byte(sampleSearchHTML))
	if len(hits) != 1 || hits[0].DoubanID != "2567698" || hits[0].Title != "三体" {
		t.Fatalf("hits=%+v", hits)
	}
	if hits[0].ThumbnailURL != "https://img.doubanio.com/s.jpg" {
		t.Fatalf("thumb=%q", hits[0].ThumbnailURL)
	}
	if hits[0].Rating == nil || *hits[0].Rating != 4.45 {
		t.Fatalf("rating=%v", hits[0].Rating)
	}

	det, err := ParseDetailHTML([]byte(sampleDetailHTML), "2567698")
	if err != nil || det == nil {
		t.Fatalf("det=%v err=%v", det, err)
	}
	if det.ISBN13 != "9787536692930" || det.PageCount == nil || *det.PageCount != 302 {
		t.Fatalf("det=%+v", det)
	}
	if det.SeriesName != "地球往事" || det.ReviewCount == nil || *det.ReviewCount != 520000 {
		t.Fatalf("det=%+v", det)
	}
	if len(det.Categories) != 2 || det.Categories[0] != "科幻" {
		t.Fatalf("cats=%v", det.Categories)
	}
}

func TestClientSearchOffline(t *testing.T) {
	c := Client{
		SearchBaseURL: "https://mock.douban/search?q=",
		BookBaseURL:   "https://mock.douban/subject/",
		HTTP: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				body := sampleDetailHTML
				if strings.Contains(req.URL.String(), "/search") {
					body = sampleSearchHTML
				}
				return &http.Response{
					StatusCode: 200,
					Header:     make(http.Header),
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			}),
		},
	}
	res, err := c.Search(context.Background(), "三体", "刘慈欣", "")
	if err != nil || len(res) != 1 {
		t.Fatalf("res=%+v err=%v", res, err)
	}
	if res[0].ISBN13 != "9787536692930" || res[0].ThumbnailURL != "https://img.doubanio.com/l.jpg" {
		t.Fatalf("res[0]=%+v", res[0])
	}
}
