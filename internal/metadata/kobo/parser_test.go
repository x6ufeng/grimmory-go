package kobo

import (
	"encoding/json"
	"fmt"
	"testing"
	"unicode/utf8"
)

const searchHTML = `<html><body><script id="__NEXT_DATA__" type="application/json">{"props":{"pageProps":{"searchResultSSR":{"Items":[
  {"Book":{"Title":"Dune","Subtitle":"Book One","Contributors":"Frank Herbert",
    "ContributorRoles":[{"Name":"Frank Herbert","Role":"Author"},{"Name":"Someone","Role":"Translator"}],
    "SeriesName":"Dune","SeriesNumber":"1","SeriesNumberFloat":1,"ISBN":"9781101658055",
    "PublicationDate":"2003-08-26T00:00:00.0000000Z","Language":"en","PublisherName":"Penguin",
    "Description":"\u003cp\u003e\u003cstrong\u003eClassic\u003c/strong\u003e masterpiece\u003c/p\u003e\u003cscript\u003ex\u003c/script\u003e",
    "ImageId":"2bd0e164-5c02-4e40-a43a-17d2fd5451b7","Slug":"dune-2"}},
  {"Book":{"Title":"Kobo only","Contributors":"A, B","ISBN":"4310000054088","Slug":"x"}}
]}}}}</script></body></html>`

const productHTML = `<html lang="zh-tw"><head>
<meta property="og:url" content="https://www.kobo.com/tw/zh/ebook/abc" />
<meta property="og:image" content="https://cdn.kobo.com/book-images/0f3446a0-1c35-4c36-a0d7-a4f6e48151a0/1200/1200/False/abc.jpg" />
</head><body>
<h1 class="title product-field">三體</h1>
<span class="visible-contributors"><a href="/tw/zh/author/x">劉慈欣</a></span>
<span class="series product-field"><span class="sequenced-name-prefix">第 2 集 - </span><span class="product-sequence-field"><a href="/s">地球往事</a></span></span>
<div data-full-synopsis=""><p>人類不斷向宇宙發出訊號</p></div>
<div data-kobo-gizmo-config='{"googleBook":"{\"@type\": \"Book\", \"name\": \"三體\", \"genre\": [\"科幻小說與奇幻小說\", \"幻想\"], \"inLanguage\": \"zh\", \"numberOfPages\": 412, \"publisher\": {\"name\": \"城邦出版集團\"}, \"workExample\": {\"isbn\": \"9789862626078\", \"datePublished\": \"2023-03-07T00:00:00Z\", \"alternativeHeadline\": \"\", \"image\": \"https://cdn.kobo.com/book-images/0f3446a0-1c35-4c36-a0d7-a4f6e48151a0/180/1000/False/abc.jpg\"}}"}'></div>
</body></html>`

func TestSearchURL(t *testing.T) {
	got := SearchURL("tw/zh", "三體 劉慈欣")
	want := "https://www.kobo.com/tw/zh/search?query=%E4%B8%89%E9%AB%94%20%E5%8A%89%E6%85%88%E6%AC%A3&fcmedia=Book"
	if got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}

func TestNormalizeStore(t *testing.T) {
	if NormalizeStore("TW/ZH") != "tw/zh" {
		t.Fatal(NormalizeStore("TW/ZH"))
	}
	if NormalizeStore("../evil") != DefaultStore {
		t.Fatal("expected default store")
	}
}

func TestParseSearchPage(t *testing.T) {
	results := ParseSearchPage(searchHTML, "us/en")
	if len(results) != 2 {
		t.Fatalf("len=%d", len(results))
	}
	dune := results[0]
	if dune.Provider != "Kobo" || dune.Title != "Dune" || dune.Subtitle != "Book One" {
		t.Fatalf("title: %+v", dune)
	}
	if len(dune.Authors) != 1 || dune.Authors[0] != "Frank Herbert" {
		t.Fatalf("authors %v", dune.Authors)
	}
	if dune.SeriesName != "Dune" || dune.SeriesNumber == nil || *dune.SeriesNumber != 1 {
		t.Fatalf("series %+v", dune)
	}
	if dune.ISBN13 != "9781101658055" || dune.PublishedDate != "2003-08-26" || dune.Publisher != "Penguin" {
		t.Fatalf("ids %+v", dune)
	}
	if !contains(dune.Description, "<strong>Classic</strong>") || contains(dune.Description, "script") {
		t.Fatalf("desc %q", dune.Description)
	}
	if dune.ThumbnailURL != "https://cdn.kobo.com/book-images/2bd0e164-5c02-4e40-a43a-17d2fd5451b7/dune-2.jpg" {
		t.Fatalf("cover %s", dune.ThumbnailURL)
	}
	if dune.ExternalURL != "https://www.kobo.com/us/en/ebook/dune-2" {
		t.Fatalf("url %s", dune.ExternalURL)
	}
	other := results[1]
	if other.ISBN13 != "" {
		t.Fatalf("internal id should not be ISBN: %q", other.ISBN13)
	}
	if len(other.Authors) != 2 || other.Authors[0] != "A" || other.Authors[1] != "B" {
		t.Fatalf("authors %v", other.Authors)
	}
}

func TestParseProductPage(t *testing.T) {
	md := ParseProductPage(productHTML, "https://www.kobo.com/tw/zh/ebook/abc?sId=1")
	if md == nil {
		t.Fatal("nil")
	}
	if md.Title != "三體" || md.Subtitle != "" {
		t.Fatalf("title %+v", md)
	}
	if len(md.Authors) != 1 || md.Authors[0] != "劉慈欣" {
		t.Fatalf("authors %v", md.Authors)
	}
	if md.SeriesName != "地球往事" || md.SeriesNumber == nil || *md.SeriesNumber != 2 {
		t.Fatalf("series %s %v", md.SeriesName, md.SeriesNumber)
	}
	if md.ISBN13 != "9789862626078" || md.Publisher != "城邦出版集團" || md.PublishedDate != "2023-03-07" {
		t.Fatalf("ids %+v", md)
	}
	if md.PageCount == nil || *md.PageCount != 412 {
		t.Fatalf("pages %v", md.PageCount)
	}
	if len(md.Categories) != 2 || md.Categories[0] != "科幻小說與奇幻小說" || md.Categories[1] != "幻想" {
		t.Fatalf("cats %v", md.Categories)
	}
	if md.Description != "<p>人類不斷向宇宙發出訊號</p>" {
		t.Fatalf("desc %q", md.Description)
	}
	if md.ThumbnailURL != "https://cdn.kobo.com/book-images/0f3446a0-1c35-4c36-a0d7-a4f6e48151a0/abc.jpg" {
		t.Fatalf("cover %s", md.ThumbnailURL)
	}
	if md.ExternalURL != "https://www.kobo.com/tw/zh/ebook/abc" {
		t.Fatalf("url %s", md.ExternalURL)
	}
}

func TestParseNewLayoutProductPage(t *testing.T) {
	desc := "<p>十八年という歳月</p>"
	textRow := fmt.Sprintf("3a:T%x,%s", len(desc), desc)
	row := `4:["$","div",null,{"itemDetails":{"metadata":{"title":"ノルウェイの森","isbn":"9784062748681",` +
		`"publicationDate":"2018-12-07T00:00:00.0000000Z","languageCode":"ja","description":"$3a",` +
		`"series":{"name":"ノルウェイの森","number":"1"},` +
		`"image":{"imageId":"3a929b47-d873-4324-875c-88955c50db98","imageFile":"0EUtO.jpg"}},` +
		`"publisher":{"publisher":"講談社"},` +
		`"contributors":[{"name":"村上春樹","type":"Author"},{"name":"X","type":"Illustrator"}],` +
		`"browseCategories":[{"categories":[{"name":{"default":"Fiction & Literature","translations":{"ja-JP":"小説・文学"}}}]}]}}]` + "\n"
	push1, _ := json.Marshal([]any{1, textRow})
	push2, _ := json.Marshal([]any{1, row})
	html := `<html lang="ja-JP"><head><link rel="canonical" href="https://www.kobo.com/jp/ja/ebook/0EUtO"></head><body>` +
		`<h1 data-testid="book-title">ノルウェイの森</h1>` +
		`<script>self.__next_f.push(` + string(push1) + `)</script>` +
		`<script>self.__next_f.push(` + string(push2) + `)</script>` +
		`</body></html>`
	md := ParseProductPage(html, "https://www.kobo.com/jp/ja/ebook/0EUtO?sId=1")
	if md == nil {
		t.Fatal("nil")
	}
	if md.Title != "ノルウェイの森" || len(md.Authors) != 1 || md.Authors[0] != "村上春樹" {
		t.Fatalf("title/authors %+v", md)
	}
	if md.ISBN13 != "9784062748681" || md.Publisher != "講談社" {
		t.Fatalf("ids %+v", md)
	}
	if md.SeriesName != "ノルウェイの森" || md.SeriesNumber == nil || *md.SeriesNumber != 1 {
		t.Fatalf("series %+v", md)
	}
	if md.Description != desc {
		t.Fatalf("desc %q", md.Description)
	}
	if len(md.Categories) != 1 || md.Categories[0] != "小説・文学" {
		t.Fatalf("cats %v", md.Categories)
	}
	if md.Language != "ja" {
		t.Fatalf("lang %s", md.Language)
	}
	if md.ThumbnailURL != "https://cdn.kobo.com/book-images/3a929b47-d873-4324-875c-88955c50db98/0EUtO.jpg" {
		t.Fatalf("cover %s", md.ThumbnailURL)
	}
	if md.ExternalURL != "https://www.kobo.com/jp/ja/ebook/0EUtO" {
		t.Fatalf("url %s", md.ExternalURL)
	}
	if got := ParseProductPage(html, nilURL()); got == nil || got.ExternalURL != "https://www.kobo.com/jp/ja/ebook/0EUtO" {
		t.Fatalf("canonical fallback %+v", got)
	}
	_ = utf8.RuneCountInString(desc)
}

func nilURL() string { return "" }

func TestNonProductPageReturnsNil(t *testing.T) {
	if ParseProductPage(searchHTML, "") != nil {
		t.Fatal("search page should be nil")
	}
	if ParseProductPage("<html>Challenged | Kobo.com</html>", "") != nil {
		t.Fatal("challenge should be nil")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || (len(s) > 0 && indexOf(s, sub) >= 0))
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
