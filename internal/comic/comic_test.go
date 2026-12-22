package comic

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"douyin/internal/plugin"

	"github.com/andybalholm/brotli"
)

func TestCompositeIDAndImageTicketHelpers(t *testing.T) {
	cid := EncodeComicID("baozi", "one-piece-123")
	if cid != "baozi::one-piece-123" {
		t.Fatalf("EncodeComicID = %q", cid)
	}
	sk, id, ok := DecodeComicID(cid)
	if !ok || sk != "baozi" || id != "one-piece-123" {
		t.Fatalf("DecodeComicID = (%q, %q, %v)", sk, id, ok)
	}
	if _, _, ok := DecodeComicID("invalid"); ok {
		t.Fatal("DecodeComicID unexpectedly succeeded for invalid id")
	}

	orig := ImageTicket{
		SourceKey: "jm",
		ComicID:   "422866",
		ChapterID: "ep-1",
		ImageKey:  "https://cdn.example/00001.webp",
		Thumb:     true,
	}
	encoded := EncodeImageTicket(orig)
	if encoded == "" || strings.ContainsAny(encoded, "+/=") {
		t.Fatalf("EncodeImageTicket not URL-safe: %q", encoded)
	}
	decoded, err := DecodeImageTicket(encoded)
	if err != nil {
		t.Fatalf("DecodeImageTicket: %v", err)
	}
	if decoded != orig {
		t.Fatalf("DecodeImageTicket = %+v, want %+v", decoded, orig)
	}
}

func TestHtmlDocumentBaoziScraping(t *testing.T) {
	const sampleHTML = `<!doctype html>
<html>
<body>
  <div id="catalog" class="list-wrap active">
    <!-- comment node -->
    <div class="comics-card" data-id="c-1">
      <a class="comics-card__poster" href="/comic/c-1" title="海贼王">
        <img src="https://img.example/op.jpg" alt="cover">
      </a>
      <div class="comics-card__info">
        <div class="comics-card__title">海贼王</div>
        <div class="tags"><span class="tab">热血</span><span class="tab">冒险</span></div>
      </div>
    </div>
    <div class="comics-card" data-id="c-2">
      <a class="comics-card__poster" href="/comic/c-2" title="进击的巨人">
        <img src="https://img.example/aot.jpg" alt="cover">
      </a>
      <div class="comics-card__info">
        <div class="comics-card__title">进击的巨人</div>
        <div class="tags"><span class="tab">奇幻</span></div>
      </div>
    </div>
  </div>
</body>
</html>`

	script := fmt.Sprintf(`
class BaoziScrapeSource extends ComicSource {
  name = "Baozi Scrape Test"
  key = "baozi_scrape"
  version = "1.0.0"

  search = {
    load: async (keyword, options, page) => {
      const doc = new HtmlDocument(%q);
      const catalog = doc.getElementById("catalog");
      const classes = catalog.classNames;
      const cards = catalog.querySelectorAll(".comics-card");
      const comics = [];
      for (const card of cards) {
        // Ensure dom_querySelector searches strict descendants, not card itself.
        const nestedDiv = card.querySelector("div");
        const poster = card.querySelector("a.comics-card__poster");
        const img = poster.querySelector("img");
        const titleEl = card.querySelector(".comics-card__title");
        const tagEls = card.querySelectorAll(".tags .tab");
        const nextSib = poster.nextElementSibling;
        const prevSib = nextSib ? nextSib.previousElementSibling : null;
        const parentEl = titleEl.parent;
        const nodes = catalog.nodes;
        const nodeTypes = nodes.map(n => n.type);
        const firstElemNode = nodes.find(n => n.type === "element");
        const firstElem = firstElemNode ? firstElemNode.toElement() : null;

        comics.push(new Comic({
          id: card.attributes["data-id"],
          title: titleEl.text.trim(),
          subTitle: [
            catalog.id,
            classes.join(","),
            nestedDiv.classNames[0],
            parentEl.localName,
            prevSib ? prevSib.localName : "",
            firstElem ? firstElem.attributes["data-id"] : "",
            nodeTypes.includes("comment") ? "has-comment" : "no-comment",
            titleEl.innerHTML,
          ].join("|"),
          cover: img.attributes["src"],
          tags: tagEls.map(t => t.text.trim()),
        }));
      }
      doc.dispose();
      return { comics, maxPage: 1 };
    }
  }
}
`, sampleHTML)

	src, err := NewVeneraSource(script, "", "", t.TempDir(), "", false, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	res, err := src.Search(context.Background(), "海贼", nil, 1, "")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(res.Items) != 2 {
		t.Fatalf("got %d items, want 2", len(res.Items))
	}
	first := res.Items[0]
	if first.ID != "c-1" || first.Title != "海贼王" || first.Cover != "https://img.example/op.jpg" {
		t.Fatalf("unexpected first item: %+v", first)
	}
	if len(first.Tags) != 2 || first.Tags[0] != "热血" || first.Tags[1] != "冒险" {
		t.Fatalf("unexpected tags: %v", first.Tags)
	}
	wantSub := "catalog|list-wrap,active|comics-card__info|div|a|c-1|has-comment|海贼王"
	if first.Subtitle != wantSub {
		t.Fatalf("subtitle = %q, want %q", first.Subtitle, wantSub)
	}
}

func TestConvertCryptoAndEncodings(t *testing.T) {
	// Generate a real 1024-bit RSA key for Convert.decryptRsa testing.
	rsaKey, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatalf("rsa.GenerateKey: %v", err)
	}
	privPEM := string(pem.EncodeToMemory(&pem.Block{
		Type:  "RSA PRIVATE KEY",
		Bytes: x509.MarshalPKCS1PrivateKey(rsaKey),
	}))
	rsaCipher, err := rsa.EncryptPKCS1v15(rand.Reader, &rsaKey.PublicKey, []byte("rsa-secret-ok"))
	if err != nil {
		t.Fatalf("rsa.EncryptPKCS1v15: %v", err)
	}
	rsaCipherB64 := base64.StdEncoding.EncodeToString(rsaCipher)

	// Reference AES-CBC ciphertext computed in Go to verify exact interop.
	aesKey := []byte("0123456789abcdef")
	aesIV := []byte("abcdef0123456789")
	block, _ := aes.NewCipher(aesKey)
	padded := pkcs7Pad([]byte("hello-aes-cbc"), aes.BlockSize)
	cbcOut := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, aesIV).CryptBlocks(cbcOut, padded)
	cbcExpectedB64 := base64.StdEncoding.EncodeToString(cbcOut)

	script := fmt.Sprintf(`
class CryptoTestSource extends ComicSource {
  name = "Crypto Test"
  key = "crypto_test"

  search = {
    load: async () => {
      const utf8Bytes = Convert.encodeUtf8("你好Venera");
      const utf8Back = Convert.decodeUtf8(utf8Bytes);

      const gbkBytes = Convert.encodeGbk("中文GBK");
      const gbkHex = Convert.hexEncode(gbkBytes);
      const gbkBack = Convert.decodeGbk(gbkBytes);

      const b64 = Convert.encodeBase64(utf8Bytes);
      const b64Back = Convert.decodeUtf8(Convert.decodeBase64(b64));

      const md5Hex = Convert.hexEncode(Convert.md5(Convert.encodeUtf8("abc")));
      const sha1Hex = Convert.hexEncode(Convert.sha1(Convert.encodeUtf8("abc")));
      const sha256Hex = Convert.hexEncode(Convert.sha256(Convert.encodeUtf8("abc")));
      const sha512Hex = Convert.hexEncode(Convert.sha512(Convert.encodeUtf8("abc")));

      const hmacHex = Convert.hmacString(Convert.encodeUtf8("key"), Convert.encodeUtf8("The quick brown fox jumps over the lazy dog"), "sha256");
      const hmacBytesHex = Convert.hexEncode(Convert.hmac(Convert.encodeUtf8("key"), Convert.encodeUtf8("The quick brown fox jumps over the lazy dog"), "sha256"));

      const k = Convert.encodeUtf8("0123456789abcdef");
      const iv = Convert.encodeUtf8("abcdef0123456789");

      // Venera raw AES-CBC: returns full decrypted blocks including PKCS7 pad bytes
      // so sources like ccc.js can strip padLen manually.
      const cbcEnc = Convert.encryptAesCbc(Convert.encodeUtf8("hello-aes-cbc"), k, iv);
      const cbcEncB64 = Convert.encodeBase64(cbcEnc);
      const cbcDecRaw = new Uint8Array(Convert.decryptAesCbc(cbcEnc, k, iv));
      const cbcPadLen = cbcDecRaw[cbcDecRaw.length - 1];
      const cbcDec = Convert.decodeUtf8(cbcDecRaw.slice(0, cbcDecRaw.length - cbcPadLen));

      // Block-aligned 16-byte input encrypts & decrypts verbatim without adding a pad block.
      const ecbEnc = Convert.encryptAesEcb(Convert.encodeUtf8("0123456789abcdef"), k);
      const ecbDec = Convert.decodeUtf8(Convert.decryptAesEcb(ecbEnc, k));
      const isArrayBuffer = (cbcEnc instanceof ArrayBuffer);

      const cfbEnc = Convert.encryptAesCfb(Convert.encodeUtf8("hello-cfb"), k, iv);
      const cfbDec = Convert.decodeUtf8(Convert.decryptAesCfb(cfbEnc, k, iv));

      const ofbEnc = Convert.encryptAesOfb(Convert.encodeUtf8("hello-ofb"), k, iv);
      const ofbDec = Convert.decodeUtf8(Convert.decryptAesOfb(ofbEnc, k, iv));

      const rsaDec = Convert.decodeUtf8(Convert.decryptRsa(Convert.decodeBase64(%q), %q));

      const uuid = createUuid();
      const computed = await compute((a, b) => a + b, 19, 23);
      const computedCode = await compute("function add(a, b) { return a + b; }\nadd;", 100, 23);

      const payload = JSON.stringify({
        utf8Back,
        gbkHex,
        gbkBack,
        b64Back,
        md5Hex,
        sha1Hex,
        sha256Hex,
        sha512Len: sha512Hex.length,
        hmacHex,
        hmacMatch: hmacHex === hmacBytesHex,
        cbcEncB64,
        cbcDec,
        cbcPadLen,
        ecbDec,
        isArrayBuffer,
        cfbDec,
        ofbDec,
        rsaDec,
        uuidLen: uuid.length,
        computed,
        computedCode,
      });
      return { comics: [new Comic({ id: "1", title: "ok", description: payload })], maxPage: 1 };
    }
  }
}
`, rsaCipherB64, privPEM)

	src, err := NewVeneraSource(script, "", "", t.TempDir(), "", false, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	res, err := src.Search(context.Background(), "", nil, 1, "")
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	var got struct {
		UTF8Back      string `json:"utf8Back"`
		GBKHex        string `json:"gbkHex"`
		GBKBack       string `json:"gbkBack"`
		B64Back       string `json:"b64Back"`
		MD5Hex        string `json:"md5Hex"`
		SHA1Hex       string `json:"sha1Hex"`
		SHA256Hex     string `json:"sha256Hex"`
		SHA512Len     int    `json:"sha512Len"`
		HMACHex       string `json:"hmacHex"`
		HMACMatch     bool   `json:"hmacMatch"`
		CBCEncB64     string `json:"cbcEncB64"`
		CBCDec        string `json:"cbcDec"`
		CBCPadLen     int    `json:"cbcPadLen"`
		ECBDec        string `json:"ecbDec"`
		IsArrayBuffer bool   `json:"isArrayBuffer"`
		CFBDec        string `json:"cfbDec"`
		OFBDec        string `json:"ofbDec"`
		RSADec        string `json:"rsaDec"`
		UUIDLen       int    `json:"uuidLen"`
		Computed      int    `json:"computed"`
		ComputedCode  int    `json:"computedCode"`
	}
	if err := json.Unmarshal([]byte(res.Items[0].Description), &got); err != nil {
		t.Fatalf("unmarshal crypto result: %v", err)
	}
	if got.UTF8Back != "你好Venera" || got.B64Back != "你好Venera" {
		t.Errorf("utf8/base64 roundtrip failed: %+v", got)
	}
	if got.GBKBack != "中文GBK" || got.GBKHex != "d6d0cec447424b" {
		t.Errorf("gbk roundtrip failed: hex=%q back=%q", got.GBKHex, got.GBKBack)
	}
	if got.MD5Hex != "900150983cd24fb0d6963f7d28e17f72" {
		t.Errorf("md5 = %q", got.MD5Hex)
	}
	if got.SHA1Hex != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Errorf("sha1 = %q", got.SHA1Hex)
	}
	if got.SHA256Hex != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha256 = %q", got.SHA256Hex)
	}
	if got.SHA512Len != 128 {
		t.Errorf("sha512 len = %d, want 128", got.SHA512Len)
	}
	if got.HMACHex != "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8" || !got.HMACMatch {
		t.Errorf("hmac = %q (match=%v)", got.HMACHex, got.HMACMatch)
	}
	if got.CBCEncB64 != cbcExpectedB64 || got.CBCDec != "hello-aes-cbc" || got.CBCPadLen != 3 || !got.IsArrayBuffer {
		t.Errorf("aes-cbc failed: got=%q want=%q dec=%q pad=%d ab=%v", got.CBCEncB64, cbcExpectedB64, got.CBCDec, got.CBCPadLen, got.IsArrayBuffer)
	}
	if got.ECBDec != "0123456789abcdef" || got.CFBDec != "hello-cfb" || got.OFBDec != "hello-ofb" {
		t.Errorf("aes ecb/cfb/ofb failed: %q / %q / %q", got.ECBDec, got.CFBDec, got.OFBDec)
	}
	if got.RSADec != "rsa-secret-ok" {
		t.Errorf("rsa decrypt = %q", got.RSADec)
	}
	if got.UUIDLen != 36 || got.Computed != 42 || got.ComputedCode != 123 {
		t.Errorf("uuidLen=%d computed=%d computedCode=%d", got.UUIDLen, got.Computed, got.ComputedCode)
	}
}

func TestVeneraSourceFullCapabilities(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["user"] != "alice" || body["pass"] != "s3cr3t" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "tok-999", Path: "/"})
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/whoami":
			ck, err := r.Cookie("sid")
			if err != nil {
				_, _ = w.Write([]byte(`{"user":"guest"}`))
				return
			}
			// Also test brotli compression response decoding.
			w.Header().Set("Content-Encoding", "br")
			bw := brotli.NewWriter(w)
			_, _ = bw.Write([]byte(fmt.Sprintf(`{"user":"%s"}`, ck.Value)))
			_ = bw.Close()
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
// Test comment containing class Fake extends ComicSource {}
class FullVeneraSource extends ComicSource {
  name = "Full Feature Source"
  key = "full_feat"
  version = "2.1.0"
  minAppVersion = "1.4.0"
  url = %q
  description = "Covers explore, category, search, chapters, settings, KV, account"

  settings = {
    domain: {
      title: "Mirror Domain",
      type: "select",
      options: [
        { value: "main", text: "Main" },
        { value: "alt", text: "Alt" }
      ],
      default: "main"
    },
    hd: {
      title: "HD Mode",
      type: "switch",
      default: true
    }
  }

  init() {
    const count = this.loadData("init_count") || 0;
    this.saveData("init_count", count + 1);
  }

  explore = [
    {
      title: "Shelves",
      type: "multiPartPage",
      load: async (page) => [
        { title: "Hot", comics: [new Comic({ id: "h1", title: "Hot 1", subTitle: this.loadSetting("domain") })] },
        { title: "New", comics: [new Comic({ id: "n1", title: "New 1" })] },
      ]
    },
    {
      title: "SingleMulti",
      type: "singlePageWithMultiPart",
      load: async () => ({
        "Weekly": [new Comic({ id: "w1", title: "Weekly 1" })],
        "Monthly": [new Comic({ id: "m1", title: "Monthly 1" })],
      })
    },
    {
      title: "Paged",
      type: "multiPageComicList",
      load: async (page) => ({
        comics: [new Comic({ id: "p-" + page, title: "Page " + page })],
        maxPage: 3
      })
    },
    {
      title: "Cursor",
      type: "multiPageComicList",
      loadNext: async (next) => {
        if (!next) {
          return { comics: [new Comic({ id: "cur-1", title: "Cursor 1" })], next: "tok2" };
        }
        return { comics: [new Comic({ id: "cur-2", title: "Cursor 2" })], next: null };
      }
    }
  ]

  category = {
    title: "Genres",
    parts: [
      {
        name: "Fixed",
        type: "fixed",
        categories: ["Action", "Sci-Fi"],
        categoryParams: ["act", "sf"],
        itemType: "category"
      },
      {
        name: "Dynamic",
        type: "dynamic",
        loader: async () => ["Indie", { label: "Classic", category: "classic", param: "cls" }]
      }
    ]
  }

  categoryComics = {
    optionList: [
      { label: "Sort", options: ["hot-Popular", "new-Newest"] }
    ],
    load: async (cat, param, options, page) => ({
      comics: [new Comic({ id: cat + ":" + (param || "") + ":" + options[0], title: "Cat " + cat })],
      maxPage: 2
    })
  }

  search = {
    optionList: [
      { options: ["all-All", "done-Completed"] }
    ],
    loadNext: async (keyword, options, next) => {
      const who = await Network.get(this.url + "/whoami");
      const parsed = JSON.parse(who.body);
      const initCount = this.loadData("init_count");
      if (!next) {
        return {
          comics: [new Comic({
            id: "s1",
            title: keyword + ":" + options[0],
            subTitle: parsed.user + ":" + initCount,
          })],
          next: "page2"
        };
      }
      return {
        comics: [new Comic({ id: "s2", title: keyword + ":p2" })],
        next: null
      };
    }
  }

  comic = {
    loadInfo: async (id) => {
      if (id === "shape-null") {
        return new ComicDetails({ title: "Single Chapter", chapters: null });
      }
      if (id === "shape-map") {
        const m = new Map();
        m.set("100", "Ch 100");
        m.set("20", "Ch 20");
        m.set("3", "Ch 3");
        return new ComicDetails({ title: "Ordered Map", chapters: m, tags: new Map([["Author", ["Oda"]]]) });
      }
      if (id === "shape-grouped-obj") {
        return new ComicDetails({
          title: "Grouped Obj",
          chapters: {
            "Main": { "m1": "Ep 1", "m2": "Ep 2" },
            "Extra": { "e1": "Omake 1" }
          }
        });
      }
      if (id === "shape-array") {
        return new ComicDetails({
          title: "Flat Array",
          chapters: [{ id: "a1", title: "First" }, { id: "a2", title: "Second" }]
        });
      }
      if (id === "shape-grouped-array") {
        return new ComicDetails({
          title: "Grouped Array",
          chapters: [
            { title: "Vol 1", chapters: [{ id: "v1-1", title: "Ch 1" }, { id: "v1-2", title: "Ch 2" }] },
            { title: "Vol 2", chapters: [{ id: "v2-1", title: "Ch 3" }] }
          ]
        });
      }
      return new ComicDetails({ title: "Default" });
    },
    loadEp: async (comicId, epId) => ({
      images: [comicId + "/" + (epId || "single") + "/01.jpg", comicId + "/" + (epId || "single") + "/02.jpg"]
    })
  }

  account = {
    login: async (acc, pwd) => {
      const res = await Network.post(this.url + "/login", { "Content-Type": "application/json" }, { user: acc, pass: pwd });
      if (res.status !== 200) throw new Error("bad credentials");
    },
    logout: () => {
      this.deleteData("session_note");
    }
  }
}
`, srv.URL)

	dir := t.TempDir()
	src, err := NewVeneraSource(script, srv.URL, "", dir, "", true, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	ctx := context.Background()
	meta := src.Meta()
	if meta.Key != "full_feat" || !meta.HasExplore || !meta.HasCategory || !meta.HasSearch || !meta.HasAccountLogin {
		t.Fatalf("unexpected meta: %+v", meta)
	}
	if len(meta.ExploreTabs) != 4 || len(meta.SettingsSchema) != 2 {
		t.Fatalf("unexpected tabs/settings: tabs=%d settings=%d", len(meta.ExploreTabs), len(meta.SettingsSchema))
	}

	// Settings override
	if err := src.SetSetting("domain", "alt"); err != nil {
		t.Fatalf("SetSetting: %v", err)
	}

	// Explore: multiPartPage
	exp0, err := src.Explore(ctx, 0, 1, "")
	if err != nil || len(exp0.Shelves) != 2 || exp0.Shelves[0].Items[0].Subtitle != "alt" {
		t.Fatalf("Explore[0]: err=%v res=%+v", err, exp0)
	}
	// Explore: singlePageWithMultiPart
	exp1, err := src.Explore(ctx, 1, 1, "")
	if err != nil || len(exp1.Shelves) != 2 {
		t.Fatalf("Explore[1]: err=%v res=%+v", err, exp1)
	}
	// Explore: multiPageComicList (page)
	exp2, err := src.Explore(ctx, 2, 1, "")
	if err != nil || !exp2.HasMore || exp2.MaxPage != 3 || len(exp2.Items) != 1 {
		t.Fatalf("Explore[2]: err=%v res=%+v", err, exp2)
	}
	// Explore: multiPageComicList (cursor)
	exp3a, err := src.Explore(ctx, 3, 1, "")
	if err != nil || !exp3a.HasMore || exp3a.NextCursor != "tok2" {
		t.Fatalf("Explore[3] page 1: err=%v res=%+v", err, exp3a)
	}
	exp3b, err := src.Explore(ctx, 3, 2, exp3a.NextCursor)
	if err != nil || exp3b.HasMore || exp3b.Items[0].ID != "cur-2" {
		t.Fatalf("Explore[3] page 2: err=%v res=%+v", err, exp3b)
	}

	// Categories + CategoryComics
	catPage, err := src.Categories(ctx)
	if err != nil || len(catPage.Parts) != 2 || len(catPage.Filters) != 1 {
		t.Fatalf("Categories: err=%v res=%+v", err, catPage)
	}
	if catPage.Filters[0].Options[0].Value != "hot" || catPage.Filters[0].Options[0].Text != "Popular" {
		t.Fatalf("unexpected filter option: %+v", catPage.Filters[0].Options[0])
	}
	catComics, err := src.CategoryComics(ctx, "Action", "act", nil, 1)
	if err != nil || len(catComics.Items) != 1 || catComics.Items[0].ID != "Action:act:hot" {
		t.Fatalf("CategoryComics: err=%v res=%+v", err, catComics)
	}

	// Account login + brotli /whoami + cookie persistence
	if err := src.Login(ctx, "alice", "s3cr3t"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if !src.Meta().SignedIn {
		t.Fatal("expected SignedIn == true after login")
	}
	sr1, err := src.Search(ctx, "dragon", nil, 1, "")
	if err != nil || len(sr1.Items) != 1 || !strings.HasPrefix(sr1.Items[0].Subtitle, "tok-999:") {
		t.Fatalf("Search after login: err=%v res=%+v", err, sr1)
	}
	sr2, err := src.Search(ctx, "dragon", nil, 2, sr1.NextCursor)
	if err != nil || sr2.HasMore || sr2.Items[0].ID != "s2" {
		t.Fatalf("Search next cursor: err=%v res=%+v", err, sr2)
	}

	// Reload source from same dir to verify cookies, settings, and KV persisted!
	_ = src.Close()
	src2, err := NewVeneraSource(script, srv.URL, "", dir, "", true, true)
	if err != nil {
		t.Fatalf("reload NewVeneraSource: %v", err)
	}
	defer src2.Close()
	if !src2.Meta().SignedIn {
		t.Fatal("expected SignedIn == true after reload")
	}
	if src2.Meta().Settings["domain"] != "alt" {
		t.Fatalf("expected persisted setting domain=alt, got %v", src2.Meta().Settings["domain"])
	}
	srReload, err := src2.Search(ctx, "reloaded", nil, 1, "")
	if err != nil || !strings.HasPrefix(srReload.Items[0].Subtitle, "tok-999:2") {
		t.Fatalf("Search after reload (cookie + KV): err=%v item=%+v", err, srReload.Items)
	}

	// Logout clears cookies
	if err := src2.Logout(ctx); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if src2.Meta().SignedIn {
		t.Fatal("expected SignedIn == false after logout")
	}

	// All chapter shapes
	dNull, err := src2.LoadInfo(ctx, "shape-null")
	if err != nil || len(dNull.Chapters) != 0 {
		t.Fatalf("shape-null: err=%v chapters=%+v", err, dNull.Chapters)
	}
	dMap, err := src2.LoadInfo(ctx, "shape-map")
	if err != nil || len(dMap.Chapters) != 1 || len(dMap.Chapters[0].Chapters) != 3 {
		t.Fatalf("shape-map: err=%v chapters=%+v", err, dMap.Chapters)
	}
	// Verify Map preserved numeric-string insertion order ("100", "20", "3")!
	if dMap.Chapters[0].Chapters[0].ID != "100" || dMap.Chapters[0].Chapters[1].ID != "20" || dMap.Chapters[0].Chapters[2].ID != "3" {
		t.Fatalf("shape-map order not preserved: %+v", dMap.Chapters[0].Chapters)
	}
	if len(dMap.TagGroups["Author"]) != 1 || dMap.TagGroups["Author"][0] != "Oda" {
		t.Fatalf("shape-map TagGroups = %+v", dMap.TagGroups)
	}
	dGrpObj, err := src2.LoadInfo(ctx, "shape-grouped-obj")
	if err != nil || len(dGrpObj.Chapters) != 2 || len(dGrpObj.Chapters[0].Chapters) != 2 || len(dGrpObj.Chapters[1].Chapters) != 1 {
		t.Fatalf("shape-grouped-obj: err=%v chapters=%+v", err, dGrpObj.Chapters)
	}
	dArr, err := src2.LoadInfo(ctx, "shape-array")
	if err != nil || len(dArr.Chapters) != 1 || len(dArr.Chapters[0].Chapters) != 2 {
		t.Fatalf("shape-array: err=%v chapters=%+v", err, dArr.Chapters)
	}
	dGrpArr, err := src2.LoadInfo(ctx, "shape-grouped-array")
	if err != nil || len(dGrpArr.Chapters) != 2 || dGrpArr.Chapters[1].Chapters[0].Index != 2 {
		t.Fatalf("shape-grouped-array: err=%v chapters=%+v", err, dGrpArr.Chapters)
	}

	// LoadEp
	pages, err := src2.LoadEp(ctx, "shape-grouped-array", "v1-1")
	if err != nil || len(pages) != 2 || pages[0].ImageKey != "shape-grouped-array/v1-1/01.jpg" {
		t.Fatalf("LoadEp: err=%v pages=%+v", err, pages)
	}
}

func TestImagePipelineHeadersFallbackXORAndJMDescramble(t *testing.T) {
	// Build a 20x40 PNG with 4 distinct horizontal 10px strips:
	// Expected unscrambled top-to-bottom: Red, Green, Blue, Yellow.
	stripColors := []color.NRGBA{
		{R: 255, G: 0, B: 0, A: 255},   // strip 0 (top)
		{R: 0, G: 255, B: 0, A: 255},   // strip 1
		{R: 0, G: 0, B: 255, A: 255},   // strip 2
		{R: 255, G: 255, B: 0, A: 255}, // strip 3 (bottom)
	}
	const imgW, imgH, numStrips = 20, 40, 4
	stripH := imgH / numStrips

	// Scrambled image has strips stored in reverse vertical order (3, 2, 1, 0).
	scrambled := image.NewNRGBA(image.Rect(0, 0, imgW, imgH))
	for i := 0; i < numStrips; i++ {
		c := stripColors[numStrips-1-i]
		for y := i * stripH; y < (i+1)*stripH; y++ {
			for x := 0; x < imgW; x++ {
				scrambled.SetNRGBA(x, y, c)
			}
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, scrambled); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	// XOR-encrypt the PNG bytes with 0x5A to test onResponse decryption too!
	const xorKey = byte(0x5A)
	encryptedPNG := make([]byte, pngBuf.Len())
	for i, b := range pngBuf.Bytes() {
		encryptedPNG[i] = b ^ xorKey
	}

	var primaryHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "https://jm.example/read" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if r.URL.Path == "/primary.png" {
			primaryHits.Add(1)
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if r.URL.Path == "/fallback.png" {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(encryptedPNG)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
class JMStyleSource extends ComicSource {
  name = "JM Style Source"
  key = "jm_style"

  comic = {
    onImageLoad: (url, comicId, epId) => {
      const modifyImage = %s
        function modifyImage(image) {
          // Verify sandbox has no Network/fetch access.
          if (typeof Network !== "undefined" || typeof sendMessage !== "undefined") {
            throw new Error("sandbox leaked network globals");
          }
          const w = image.width;
          const h = image.height;
          const num = 4;
          const sliceH = Math.floor(h / num);
          const out = Image.empty(w, h);
          for (let i = 0; i < num; i++) {
            const srcY = h - sliceH * (i + 1);
            const dstY = sliceH * i;
            out.fillImageRangeAt(0, dstY, image, 0, srcY, w, sliceH);
          }
          return out;
        }
      %s;
      const xorDecrypt = async (buffer) => {
        if (!(buffer instanceof ArrayBuffer)) {
          throw new Error("expected ArrayBuffer in onResponse");
        }
        // Match comic_walker.js: in-place mutation of ArrayBuffer via compute(codeString, buffer).
        const script = "function decrypt(buf) { const v = new Uint8Array(buf); for (let i = 0; i < v.length; i++) v[i] ^= 0x5A; return buf; }\ndecrypt;";
        return await compute(script, buffer);
      };
      return {
        url: %q + "/primary.png",
        headers: { Referer: "https://jm.example/read" },
        modifyImage,
        onResponse: xorDecrypt,
        onLoadFailed: () => ({
          url: %q + "/fallback.png",
          headers: { Referer: "https://jm.example/read" },
          onResponse: xorDecrypt,
        })
      };
    }
  }
}
`, "`", "`", srv.URL, srv.URL)

	src, err := NewVeneraSource(script, srv.URL, "", t.TempDir(), "", true, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	outBytes, ct, err := src.FetchImage(context.Background(), ImageTicket{
		SourceKey: "jm_style",
		ComicID:   "422866",
		ChapterID: "ep1",
		ImageKey:  "page-1",
	})
	if err != nil {
		t.Fatalf("FetchImage: %v", err)
	}
	if primaryHits.Load() != 1 {
		t.Fatalf("expected 1 primary hit before fallback, got %d", primaryHits.Load())
	}
	if ct != "image/png" {
		t.Fatalf("contentType = %q, want image/png", ct)
	}
	decoded, err := png.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("png.Decode output: %v", err)
	}
	if decoded.Bounds().Dx() != imgW || decoded.Bounds().Dy() != imgH {
		t.Fatalf("output dims = %v, want %dx%d", decoded.Bounds(), imgW, imgH)
	}
	for i, want := range stripColors {
		y := i*stripH + stripH/2
		got := color.NRGBAModel.Convert(decoded.At(imgW/2, y)).(color.NRGBA)
		if got != want {
			t.Errorf("strip %d pixel at (%d,%d) = %+v, want %+v", i, imgW/2, y, got, want)
		}
	}

	// Also verify copyRange + copyAndRotate90 + fillImageAt in runModifyImage.
	rotBytes, _, err := runModifyImage(context.Background(), outBytes, `
		function modifyImage(image) {
			const topHalf = image.copyRange(0, 0, 20, 20);
			const rot = topHalf.copyAndRotate90();
			const canvas = Image.empty(rot.width, rot.height);
			canvas.fillImageAt(0, 0, rot);
			return canvas;
		}
	`)
	if err != nil {
		t.Fatalf("runModifyImage rotate: %v", err)
	}
	rotImg, err := png.Decode(bytes.NewReader(rotBytes))
	if err != nil {
		t.Fatalf("decode rotated png: %v", err)
	}
	// Top half had Red on y=[0..9], Green on y=[10..19].
	// After 90deg clockwise rotation: Red moves to right half (x=[10..19]), Green moves to left half (x=[0..9]).
	leftPx := color.NRGBAModel.Convert(rotImg.At(5, 5)).(color.NRGBA)
	rightPx := color.NRGBAModel.Convert(rotImg.At(15, 5)).(color.NRGBA)
	if leftPx != stripColors[1] || rightPx != stripColors[0] {
		t.Fatalf("rotated pixels left=%+v right=%+v, want green/red", leftPx, rightPx)
	}
}

func TestSSRFGuard(t *testing.T) {
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("local-ok"))
	}))
	defer localSrv.Close()

	// Default client (AllowLocal == false) blocks loopback, private, CGNAT, and metadata IPs.
	netStrict := newComicNetClient("", "ssrf_test", "", false)
	defer netStrict.Close()

	blockedURLs := []string{
		localSrv.URL,
		"http://localhost:8080/test",
		"http://10.0.0.1/secret",
		"http://192.168.1.1/router",
		"http://100.64.0.1/cgnat",
		"http://169.254.169.254/latest/meta-data/",
		"http://[::1]:8080/",
		"file:///etc/passwd",
	}
	for _, u := range blockedURLs {
		_, err := netStrict.doRequest(context.Background(), "GET", u, nil, nil, 1024)
		if err == nil {
			t.Errorf("expected SSRF block for %s, got nil error", u)
		}
		if strings.HasPrefix(u, "http") && !errors.Is(err, ErrSSRFBlocked) {
			t.Errorf("expected ErrSSRFBlocked for %s, got: %v", u, err)
		}
	}

	// Enabling AllowLocal permits loopback httptest server.
	netStrict.SetAllowLocal(true)
	resp, err := netStrict.doRequest(context.Background(), "GET", localSrv.URL, nil, nil, 1024)
	if err != nil {
		t.Fatalf("expected AllowLocal=true to succeed, got: %v", err)
	}
	if string(resp.Body) != "local-ok" {
		t.Fatalf("body = %q, want local-ok", resp.Body)
	}

	// Verify a VeneraSource with AllowLocal=false cannot reach localSrv from JS Network.get.
	script := fmt.Sprintf(`
class SSRFProbeSource extends ComicSource {
  name = "SSRF Probe"
  key = "ssrf_probe"
  search = {
    load: async () => {
      await Network.get(%q);
      return { comics: [], maxPage: 1 };
    }
  }
}
`, localSrv.URL)

	src, err := NewVeneraSource(script, "", "", t.TempDir(), "", false, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()
	if _, err := src.Search(context.Background(), "x", nil, 1, ""); err == nil {
		t.Fatal("expected JS Network.get to local server to be blocked when AllowLocal=false")
	}

	// Verify redirect to private/metadata IP is blocked by checkRedirect.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer redirSrv.Close()
	netRedir := newComicNetClient("", "ssrf_redir", "", false)
	defer netRedir.Close()
	netRedir.allowLoopbackForTest.Store(true)
	if _, err := netRedir.doRequest(context.Background(), "GET", redirSrv.URL, nil, nil, 1024); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected ErrSSRFBlocked on redirect to cloud metadata IP, got: %v", err)
	}

	// Verify a local HTTP proxy (e.g. 127.0.0.1:port) still works when AllowLocal=false
	// for public target URLs while blocking private targets.
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("via-proxy:" + r.Host))
	}))
	defer proxySrv.Close()
	netProxied := newComicNetClient("", "ssrf_proxy", proxySrv.URL, false)
	defer netProxied.Close()
	respProxied, err := netProxied.doRequest(context.Background(), "GET", "http://example.com/test", nil, nil, 1024)
	if err != nil {
		t.Fatalf("expected public URL over local proxy to succeed, got: %v", err)
	}
	if string(respProxied.Body) != "via-proxy:example.com" {
		t.Fatalf("proxied body = %q, want via-proxy:example.com", respProxied.Body)
	}
	if _, err := netProxied.doRequest(context.Background(), "GET", "http://10.0.0.1/internal", nil, nil, 1024); !errors.Is(err, ErrSSRFBlocked) {
		t.Fatalf("expected ErrSSRFBlocked for private target even over proxy, got: %v", err)
	}
}

func TestManagerEndToEndAndPersistence(t *testing.T) {
	var extraChapter atomic.Bool

	// Tiny 2x2 red PNG for cover/page fetches.
	tiny := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	tiny.SetNRGBA(0, 0, color.NRGBA{R: 200, G: 10, B: 10, A: 255})
	var tinyPNG bytes.Buffer
	_ = png.Encode(&tinyPNG, tiny)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configs/index.json":
			_, _ = w.Write([]byte(`[
				{"key":"alpha","name":"Alpha Manga","fileName":"alpha.js","version":"1.0.0","description":"First test source"},
				{"key":"beta","name":"Beta Manga","fileName":"beta.js","version":"1.2.0","description":"Second test source"}
			]`))
		case "/configs/alpha.js":
			_, _ = fmt.Fprintf(w, `
class AlphaSource extends ComicSource {
  name = "Alpha Manga"
  key = "alpha"
  version = "1.0.0"
  url = %q

  search = {
    load: async (kw, opts, page) => ({
      comics: [new Comic({ id: "a-1", title: "Alpha " + kw, cover: this.url + "/img/cover.png" })],
      maxPage: 1
    })
  }

  comic = {
    loadInfo: async (id) => {
      const res = await Network.get(this.url + "/api/alpha/" + id);
      const data = JSON.parse(res.body);
      return new ComicDetails({
        title: data.title,
        cover: this.url + "/img/cover.png",
        updateTime: data.updateTime,
        chapters: data.chapters
      });
    },
    loadEp: async (comicId, epId) => ({
      images: [this.url + "/img/p1.png", this.url + "/img/p2.png"]
    })
  }
}
`, srvURL)
		case "/configs/beta.js":
			_, _ = fmt.Fprintf(w, `
class BetaSource extends ComicSource {
  name = "Beta Manga"
  key = "beta"
  version = "1.2.0"
  url = %q

  search = {
    load: async (kw, opts, page) => ({
      comics: [new Comic({ id: "b-1", title: "Beta " + kw })],
      maxPage: 2
    })
  }
}
`, srvURL)
		case "/api/alpha/a-1":
			chapters := []map[string]string{
				{"id": "ch1", "title": "Chapter 1"},
				{"id": "ch2", "title": "Chapter 2"},
			}
			upd := "2026-01-01"
			if extraChapter.Load() {
				chapters = append(chapters, map[string]string{"id": "ch3", "title": "Chapter 3"})
				upd = "2026-01-02"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"title":      "Alpha Hero",
				"updateTime": upd,
				"chapters":   chapters,
			})
		case "/img/cover.png", "/img/p1.png", "/img/p2.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(tinyPNG.Bytes())
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	profileDir := t.TempDir()
	mgr := NewManager(profileDir, "")
	mgr.repoNet.allowLoopbackForTest.Store(true)
	ctx := context.Background()

	// 1. AddRepo with fake index.json
	repoURL := srvURL + "/configs/index.json"
	sub, err := mgr.AddRepo(ctx, repoURL)
	if err != nil {
		t.Fatalf("AddRepo: %v", err)
	}
	if len(sub.Sources) != 2 || sub.Sources[0].URL != srvURL+"/configs/alpha.js" {
		t.Fatalf("unexpected repo subscription: %+v", sub)
	}

	// 2. Install both sources from repo URLs
	for _, entry := range sub.Sources {
		if _, err := mgr.InstallSourceFromURL(ctx, entry.URL, repoURL, true); err != nil {
			t.Fatalf("InstallSourceFromURL(%s): %v", entry.Key, err)
		}
	}
	if len(mgr.Sources()) != 2 || len(mgr.EnabledSources()) != 2 {
		t.Fatalf("expected 2 enabled sources, got %d / %d", len(mgr.Sources()), len(mgr.EnabledSources()))
	}

	// 3. Cross-source Search (fan-out)
	sr, err := mgr.Search(ctx, "Hero", "", 1)
	if err != nil {
		t.Fatalf("cross-source Search: %v", err)
	}
	if len(sr.Items) != 2 || !sr.HasMore {
		t.Fatalf("expected 2 merged search items with HasMore=true, got %+v", sr)
	}

	// 4. Detail + ChapterPages + FetchImageByTicket
	detail, err := mgr.Detail(ctx, "alpha", "a-1")
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if detail.Title != "Alpha Hero" || len(detail.Chapters) != 1 || len(detail.Chapters[0].Chapters) != 2 {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	ch, err := mgr.ChapterPages(ctx, "alpha", "a-1", "ch2")
	if err != nil {
		t.Fatalf("ChapterPages: %v", err)
	}
	if ch.ComicTitle != "Alpha Hero" || ch.Title != "Chapter 2" || ch.Index != 1 || ch.Total != 2 || ch.PrevID != "ch1" || ch.NextID != "" || len(ch.Pages) != 2 {
		t.Fatalf("unexpected chapter: %+v", ch)
	}
	ticket := EncodeImageTicket(ImageTicket{
		SourceKey: "alpha",
		ComicID:   "a-1",
		ChapterID: "ch2",
		ImageKey:  ch.Pages[0].ImageKey,
	})
	imgBytes, ct, err := mgr.FetchImageByTicket(ctx, ticket)
	if err != nil || ct != "image/png" || len(imgBytes) == 0 {
		t.Fatalf("FetchImageByTicket: err=%v ct=%q len=%d", err, ct, len(imgBytes))
	}

	// 5. AddToShelf + SaveProgress + CheckShelfUpdates
	if err := mgr.AddToShelf(ShelfEntry{
		SourceKey:        "alpha",
		ComicID:          "a-1",
		Title:            detail.Title,
		Cover:            detail.Cover,
		TotalChapters:    2,
		LatestUpdateTime: detail.UpdateTime,
	}); err != nil {
		t.Fatalf("AddToShelf: %v", err)
	}
	if !mgr.IsInShelf("alpha", "a-1") {
		t.Fatal("expected IsInShelf == true")
	}
	if err := mgr.SaveProgress(ReadProgress{
		SourceKey:      "alpha",
		ComicID:        "a-1",
		ChapterID:      "ch2",
		ChapterTitle:   "Chapter 2",
		ChapterIndex:   1,
		PageIndex:      1,
		TotalPages:     2,
		ScrollFraction: 0.75,
	}); err != nil {
		t.Fatalf("SaveProgress: %v", err)
	}

	// Server publishes Chapter 3 -> CheckShelfUpdates should flag HasUpdate.
	extraChapter.Store(true)
	updatedShelf, err := mgr.CheckShelfUpdates(ctx)
	if err != nil {
		t.Fatalf("CheckShelfUpdates: %v", err)
	}
	if len(updatedShelf) != 1 || !updatedShelf[0].HasUpdate || updatedShelf[0].TotalChapters != 3 {
		t.Fatalf("expected HasUpdate=true and TotalChapters=3, got %+v", updatedShelf)
	}

	// Disable beta and verify persistence across Manager reload!
	if err := mgr.SetSourceEnabled("beta", false); err != nil {
		t.Fatalf("SetSourceEnabled: %v", err)
	}
	if err := mgr.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// 6. Reload Manager from same profileDir and verify everything persisted.
	mgr2 := NewManager(profileDir, "")
	defer mgr2.Close()

	if len(mgr2.Repos()) != 1 || mgr2.Repos()[0].URL != repoURL {
		t.Fatalf("reloaded repos = %+v", mgr2.Repos())
	}
	if len(mgr2.Sources()) != 2 || len(mgr2.EnabledSources()) != 1 || mgr2.EnabledSources()[0].Key != "alpha" {
		t.Fatalf("reloaded sources = %+v", mgr2.Sources())
	}
	shelf2 := mgr2.Shelf()
	if len(shelf2) != 1 || !shelf2[0].HasUpdate || shelf2[0].LastChapterID != "ch2" || shelf2[0].TotalChapters != 3 {
		t.Fatalf("reloaded shelf = %+v", shelf2)
	}
	prog2, ok := mgr2.GetProgress("alpha", "a-1")
	if !ok || prog2.ChapterID != "ch2" || prog2.PageIndex != 1 || prog2.ScrollFraction != 0.75 {
		t.Fatalf("reloaded progress = (%+v, %v)", prog2, ok)
	}
	// Reloaded source alpha still works live against srv.
	chReload, err := mgr2.ChapterPages(ctx, "alpha", "a-1", "ch2")
	if err != nil || chReload.PageIndex != 1 || chReload.NextID != "ch3" {
		t.Fatalf("ChapterPages after reload: err=%v ch=%+v", err, chReload)
	}
}

func TestVeneraRealWorldCompatibilityRegressions(t *testing.T) {
	// Verify real-world Venera source patterns uncovered during live testing:
	// 1. Option tokens with leading/embedded hyphens ("-全部" -> "", "-id-最新上架" -> "-id")
	// 2. showWhen / notShowWhen / item.default / optionLoader in categoryComics
	// 3. Legacy category.parts target: {action, keyword, param} (manga_dex.js)
	// 4. URLs with raw spaces & UTF-8 ("One Piece") + custom Host header (comic_walker.js)
	// 5. Image magic-byte sniffing overriding binary/octet-stream & mislabeled image/jpeg WebP
	// 6. type: "callback" setting execution
	var sawSearchQuery string
	var sawHostHeader string
	webpFake := []byte("RIFF\x24\x00\x00\x00WEBPVP8 \x18\x00\x00\x00")
	jpegFake := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0x00, 0x10, 'J', 'F', 'I', 'F', 0x00}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search":
			sawSearchQuery = r.URL.Query().Get("title")
			sawHostHeader = r.Host
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/cover.jpg":
			w.Header().Set("Content-Type", "binary/octet-stream")
			_, _ = w.Write(jpegFake)
		case "/page.webp":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(webpFake)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
class CompatSource extends ComicSource {
  name = "Compat Source"
  key = "compat_src"

  settings = {
    refreshDomains: {
      title: "Update Domains",
      type: "callback",
      callback: () => {
        this.saveData("callback_ran", "yes-v2");
      }
    }
  }

  category = {
    title: "Compat",
    parts: [
      {
        name: "Tags",
        type: "dynamic",
        loader: async () => [
          {
            label: "Action",
            target: { action: "category", keyword: "Action", param: "tag-uuid-123" }
          }
        ]
      }
    ]
  }

  categoryComics = {
    load: async (category, param, options, page) => {
      const desc = JSON.stringify({ category, param, options, cb: this.loadData("callback_ran") || "" });
      return { comics: [new Comic({ id: "c1", title: "Hit", description: desc })], maxPage: 1 };
    },
    optionList: [
      {
        options: ["-全部", "hot-热门"],
        notShowWhen: ["Ranking"]
      },
      {
        options: ["-id-最新上架", "views-最多阅读"],
        default: "-id"
      },
      {
        options: ["week-本周"],
        showWhen: ["Ranking"]
      }
    ]
  }

  search = {
    load: async (keyword, options, page) => {
      const res = await Network.get(%q + "/search?title=" + keyword, { Host: "custom.comic.example" });
      return {
        comics: [new Comic({ id: "s1", title: "Status " + res.status, description: JSON.stringify(options) })],
        maxPage: 1
      };
    },
    optionList: [
      { options: ["-全部", "jp-日漫"] },
      { options: ["-id-最新上架", "update-更新"] }
    ]
  }

  comic = {
    loadInfo: async (id) => new ComicDetails({
      title: "Compat Comic",
      cover: %q + "/cover.jpg",
      chapters: { "ch1": "Ch 1" }
    }),
    loadEp: async (comicId, epId) => ({ images: [%q + "/page.webp"] })
  }
}
`, srv.URL, srv.URL, srv.URL)

	mgr := NewManager(t.TempDir(), "")
	defer mgr.Close()
	if _, err := mgr.InstallSourceScript(script, "", "", true); err != nil {
		t.Fatalf("InstallSourceScript: %v", err)
	}

	ctx := context.Background()

	// 1. Callback setting execution.
	if err := mgr.RunSourceSettingCallback(ctx, "compat_src", "refreshDomains"); err != nil {
		t.Fatalf("RunSourceSettingCallback: %v", err)
	}

	// 2. Legacy category target parsing ({action, keyword, param}).
	catRes, err := mgr.Categories(ctx, "compat_src")
	if err != nil {
		t.Fatalf("Categories: %v", err)
	}
	if len(catRes.Parts) != 1 || len(catRes.Parts[0].Categories) != 1 {
		t.Fatalf("unexpected category parts: %+v", catRes.Parts)
	}
	first := catRes.Parts[0].Categories[0]
	if first.Category != "Action" || first.Param != "tag-uuid-123" {
		t.Fatalf("legacy target parsed as (%q, %q), want (Action, tag-uuid-123)", first.Category, first.Param)
	}

	// 3. Option token parsing ("-全部" -> "", "-id-最新上架" -> "-id") + showWhen/notShowWhen filtering.
	cc, err := mgr.CategoryComics(ctx, "compat_src", first.Category, first.Param, nil, 1)
	if err != nil || len(cc.Items) != 1 {
		t.Fatalf("CategoryComics: err=%v items=%d", err, len(cc.Items))
	}
	var catMeta struct {
		Category string   `json:"category"`
		Param    string   `json:"param"`
		Options  []string `json:"options"`
		CB       string   `json:"cb"`
	}
	if err := json.Unmarshal([]byte(cc.Items[0].Description), &catMeta); err != nil {
		t.Fatalf("unmarshal category meta: %v", err)
	}
	if catMeta.Param != "tag-uuid-123" || catMeta.CB != "yes-v2" {
		t.Fatalf("unexpected category meta: %+v", catMeta)
	}
	// For "Action": filter 0 ("") and filter 1 ("-id") apply; filter 2 (showWhen: ["Ranking"]) is omitted.
	if len(catMeta.Options) != 2 || catMeta.Options[0] != "" || catMeta.Options[1] != "-id" {
		t.Fatalf("category default options = %#v, want [\"\" \"-id\"]", catMeta.Options)
	}

	// 4. Raw space in search URL ("One Piece") + custom Host header + search option tokens.
	sp, err := mgr.Search(ctx, "One Piece", "compat_src", 1)
	if err != nil || len(sp.Items) != 1 {
		t.Fatalf("Search: err=%v items=%d", err, len(sp.Items))
	}
	if sawSearchQuery != "One Piece" {
		t.Fatalf("server received title=%q, want \"One Piece\"", sawSearchQuery)
	}
	if sawHostHeader != "custom.comic.example" {
		t.Fatalf("server received Host=%q, want \"custom.comic.example\"", sawHostHeader)
	}
	var searchOpts []string
	_ = json.Unmarshal([]byte(sp.Items[0].Description), &searchOpts)
	if len(searchOpts) != 2 || searchOpts[0] != "" || searchOpts[1] != "-id" {
		t.Fatalf("search default options = %#v, want [\"\" \"-id\"]", searchOpts)
	}

	// 5. Image magic-byte sniffing overrides binary/octet-stream (JPEG) & mislabeled image/jpeg (WebP).
	_, ctCover, err := mgr.FetchImage(ctx, ImageTicket{SourceKey: "compat_src", ComicID: "c1", ImageKey: srv.URL + "/cover.jpg", Thumb: true})
	if err != nil || ctCover != "image/jpeg" {
		t.Fatalf("cover MIME = %q (err=%v), want image/jpeg", ctCover, err)
	}
	_, ctPage, err := mgr.FetchImage(ctx, ImageTicket{SourceKey: "compat_src", ComicID: "c1", ChapterID: "ch1", ImageKey: srv.URL + "/page.webp"})
	if err != nil || ctPage != "image/webp" {
		t.Fatalf("page MIME = %q (err=%v), want image/webp", ctPage, err)
	}

	// 6. sanitizeRequestURL handles protocol-relative URLs and UTF-8 characters.
	u, err := sanitizeRequestURL("//cdn.example/img/海贼 王.jpg?q=a b")
	if err != nil || u.String() != "https://cdn.example/img/%E6%B5%B7%E8%B4%BC%20%E7%8E%8B.jpg?q=a%20b" {
		t.Fatalf("sanitizeRequestURL = (%v, %v)", u, err)
	}
}

func TestComicAdapterHomeFallthroughAndCategoryParamResolve(t *testing.T) {
	brokenScript := `
class BrokenExplore extends ComicSource {
  name = "Broken"
  key = "a_broken"
  explore = [{ title: "Home", type: "singlePageWithMultiPart", load: async () => { throw new Error("upstream 503"); } }]
}
`
	goodScript := `
class GoodExplore extends ComicSource {
  name = "Good"
  key = "b_good"
  explore = [{
    title: "Home",
    type: "singlePageWithMultiPart",
    load: async () => ({ "Hot": [new Comic({ id: "g1", title: "Good Comic" })] })
  }]
  category = {
    title: "Cats",
    parts: [{
      name: "Genre",
      type: "fixed",
      categories: ["Action"],
      itemType: "category",
      categoryParams: ["p-action-42"]
    }]
  }
  categoryComics = {
    load: async (category, param, options, page) => ({
      comics: [new Comic({ id: "cat-" + param, title: category + ":" + param })],
      maxPage: 1
    })
  }
}
`
	mgr := NewManager(t.TempDir(), "")
	defer mgr.Close()
	if _, err := mgr.InstallSourceScript(brokenScript, "", "", true); err != nil {
		t.Fatalf("install broken: %v", err)
	}
	if _, err := mgr.InstallSourceScript(goodScript, "", "", true); err != nil {
		t.Fatalf("install good: %v", err)
	}
	adapter := &PluginInstance{mgr: mgr}
	ctx := context.Background()

	// HomeFeed should fall through broken source a_broken to b_good.
	feed, err := adapter.HomeFeed(ctx, "")
	if err != nil {
		t.Fatalf("HomeFeed: %v", err)
	}
	if len(feed.Sections) == 0 || len(feed.Sections[0].Cards) == 0 || feed.Sections[0].Cards[0].Title != "Good Comic" {
		t.Fatalf("expected fallthrough to Good Comic, got %+v", feed.Sections)
	}

	// BrowseCatalog("category") without explicit param should auto-resolve param "p-action-42".
	page, err := adapter.BrowseCatalog(ctx, plugin.BrowseQuery{
		Kind:    "category",
		Filters: map[string]string{"source": "b_good", "category": "Action"},
	})
	if err != nil {
		t.Fatalf("BrowseCatalog: %v", err)
	}
	if len(page.Cards) != 1 || page.Cards[0].Title != "Action:p-action-42" {
		t.Fatalf("expected auto-resolved param p-action-42, got %+v", page.Cards)
	}
}

func TestPerSourceNetworkRoutingAndGlobalSetProxyIsolation(t *testing.T) {
	proxyGlobal1 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("via-global1:" + r.Host))
	}))
	defer proxyGlobal1.Close()

	proxyGlobal2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("via-global2:" + r.Host))
	}))
	defer proxyGlobal2.Close()

	var customHits atomic.Int32
	proxyCustom := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		customHits.Add(1)
		ck := r.Header.Get("Cookie")
		_, _ = w.Write([]byte("via-custom:" + r.Host + ":" + ck))
	}))
	defer proxyCustom.Close()

	makeProbeScript := func(key string) string {
		return fmt.Sprintf(`
class Probe_%s extends ComicSource {
  name = "Probe %s"
  key = %q
  search = {
    load: async (kw) => {
      const res = await Network.get("http://comic-proxy-check.example/" + kw);
      return { comics: [new Comic({ id: "1", title: res.body })], maxPage: 1 };
    }
  }
}
`, key, key, key)
	}

	dir := t.TempDir()
	mgr := NewManager(dir, proxyGlobal1.URL)
	ctx := context.Background()

	for _, key := range []string{"src_global", "src_direct", "src_custom"} {
		if _, err := mgr.InstallSourceScript(makeProbeScript(key), "", "", false); err != nil {
			t.Fatalf("install %s: %v", key, err)
		}
	}

	// Validate invalid network configs return ErrInvalidNetworkConfig.
	for _, tc := range []struct {
		mode, proxy string
	}{
		{"bogus", ""},
		{"custom", ""},
		{"custom", "ftp://127.0.0.1:7890"},
		{"custom", "http://:7890"},
	} {
		if err := mgr.SetSourceNetwork("src_custom", tc.mode, tc.proxy); !errors.Is(err, ErrInvalidNetworkConfig) {
			t.Fatalf("SetSourceNetwork(%q, %q) err = %v, want ErrInvalidNetworkConfig", tc.mode, tc.proxy, err)
		}
	}

	// Seed a cookie on src_custom before switching proxy to prove CookieJar survives hot transport swap.
	if err := mgr.SourceImportWebCookies(ctx, "src_custom", "http://comic-proxy-check.example/", "sid=keepme", ""); err != nil {
		t.Fatalf("SourceImportWebCookies: %v", err)
	}
	if err := mgr.SetSourceNetwork("src_custom", NetworkModeCustom, proxyCustom.URL); err != nil {
		t.Fatalf("SetSourceNetwork(custom): %v", err)
	}
	if err := mgr.SetSourceNetwork("src_direct", NetworkModeDirect, ""); err != nil {
		t.Fatalf("SetSourceNetwork(direct): %v", err)
	}

	if got := mgr.effectiveProxyFor(NetworkModeDirect, proxyCustom.URL); got != NetworkModeDirect {
		t.Fatalf("effectiveProxyFor(direct) = %q, want direct", got)
	}
	if got := mgr.effectiveProxyFor(NetworkModeCustom, proxyCustom.URL); got != proxyCustom.URL {
		t.Fatalf("effectiveProxyFor(custom) = %q, want %q", got, proxyCustom.URL)
	}
	if got := mgr.effectiveProxyFor(NetworkModeGlobal, proxyCustom.URL); got != proxyGlobal1.URL {
		t.Fatalf("effectiveProxyFor(global) = %q, want %q", got, proxyGlobal1.URL)
	}

	// Verify initial routes.
	rGlobal, err := mgr.Search(ctx, "a", "src_global", 1)
	if err != nil || len(rGlobal.Items) != 1 || rGlobal.Items[0].Title != "via-global1:comic-proxy-check.example" {
		t.Fatalf("src_global initial search: err=%v items=%+v", err, rGlobal.Items)
	}
	rCustom, err := mgr.Search(ctx, "b", "src_custom", 1)
	if err != nil || len(rCustom.Items) != 1 || rCustom.Items[0].Title != "via-custom:comic-proxy-check.example:sid=keepme" {
		t.Fatalf("src_custom initial search (with preserved cookie): err=%v items=%+v", err, rCustom.Items)
	}

	// Direct source must have forceDirect=true and proxyFunc returning nil even with global proxy set.
	directSrc, err := mgr.sourceByKey("src_direct")
	if err != nil {
		t.Fatalf("sourceByKey(src_direct): %v", err)
	}
	reqTest, _ := http.NewRequest("GET", "http://comic-proxy-check.example/", nil)
	if pu, perr := directSrc.net.proxyFunc(reqTest); perr != nil || pu != nil {
		t.Fatalf("src_direct proxyFunc = (%v, %v), want (nil, nil)", pu, perr)
	}

	// Updating global proxy must ONLY affect src_global, preserving src_custom and src_direct!
	mgr.SetProxy(proxyGlobal2.URL)

	rGlobal2, err := mgr.Search(ctx, "c", "src_global", 1)
	if err != nil || len(rGlobal2.Items) != 1 || rGlobal2.Items[0].Title != "via-global2:comic-proxy-check.example" {
		t.Fatalf("src_global after SetProxy: err=%v items=%+v", err, rGlobal2.Items)
	}
	rCustom2, err := mgr.Search(ctx, "d", "src_custom", 1)
	if err != nil || len(rCustom2.Items) != 1 || rCustom2.Items[0].Title != "via-custom:comic-proxy-check.example:sid=keepme" {
		t.Fatalf("src_custom must stay on custom proxy after global SetProxy: err=%v items=%+v", err, rCustom2.Items)
	}
	if pu, perr := directSrc.net.proxyFunc(reqTest); perr != nil || pu != nil {
		t.Fatalf("src_direct must stay direct after global SetProxy: (%v, %v)", pu, perr)
	}

	// Close & reload from disk: verify networkMode & proxyUrl persisted and routes restored.
	_ = mgr.Close()
	mgr2 := NewManager(dir, proxyGlobal2.URL)
	defer mgr2.Close()

	metas := make(map[string]SourceMeta)
	for _, s := range mgr2.Sources() {
		metas[s.Key] = s
	}
	if metas["src_custom"].NetworkMode != NetworkModeCustom || metas["src_custom"].ProxyURL != proxyCustom.URL {
		t.Fatalf("reloaded src_custom meta = %+v", metas["src_custom"])
	}
	if metas["src_direct"].NetworkMode != NetworkModeDirect {
		t.Fatalf("reloaded src_direct meta = %+v", metas["src_direct"])
	}
	rCustomReload, err := mgr2.Search(ctx, "e", "src_custom", 1)
	if err != nil || len(rCustomReload.Items) != 1 || rCustomReload.Items[0].Title != "via-custom:comic-proxy-check.example:sid=keepme" {
		t.Fatalf("reloaded src_custom search: err=%v items=%+v", err, rCustomReload.Items)
	}
	directSrc2, _ := mgr2.sourceByKey("src_direct")
	if pu, perr := directSrc2.net.proxyFunc(reqTest); perr != nil || pu != nil {
		t.Fatalf("reloaded src_direct proxyFunc = (%v, %v), want (nil, nil)", pu, perr)
	}
}

func TestSiteURLDerivationAndWebViewCookieCurlUAAndRootDomain(t *testing.T) {
	// 1. Verify SiteURL derivation across webLoginUrl, baseUrl/domain, and script scanning (skipping github/jsdelivr/gitee).
	cases := []struct {
		name   string
		script string
		want   string
	}{
		{
			name: "prefers webLoginUrl",
			script: `
class WebLoginSrc extends ComicSource {
  key = "s_weblogin"
  url = "https://raw.githubusercontent.com/venera-app/venera-configs/main/x.js"
  baseUrl = "https://manga.example.com"
  account = { loginWithWebview: { url: "https://auth.manga.example.com/login" } }
}`,
			want: "https://auth.manga.example.com/login",
		},
		{
			name: "derives from baseUrl skipping raw.githubusercontent",
			script: `
class BaoziLike extends ComicSource {
  key = "s_baozi"
  url = "https://raw.githubusercontent.com/venera-app/venera-configs/main/baozi.js"
  baseUrl = "https://www.baozimh.com"
}`,
			want: "https://www.baozimh.com",
		},
		{
			name: "derives from bare domain skipping jsdelivr",
			script: `
class MyComicLike extends ComicSource {
  key = "s_mycomic"
  url = "https://cdn.jsdelivr.net/gh/venera-app/venera-configs/mycomic.js"
  domain = "mycomic.com"
}`,
			want: "https://mycomic.com",
		},
		{
			name: "scans script https URL skipping gitee",
			script: `
// https://github.com/venera-app/venera-configs
class GodaLike extends ComicSource {
  key = "s_goda"
  url = "https://gitee.com/mirror/venera/raw/main/goda.js"
  search = {
    load: async (kw) => {
      await Network.get("https://www.g-mh.org/search?q=" + kw);
      return { comics: [], maxPage: 1 };
    }
  }
}`,
			want: "https://www.g-mh.org",
		},
	}

	dir := t.TempDir()
	for _, tc := range cases {
		src, err := NewVeneraSource(tc.script, "", "", dir, "", false, true)
		if err != nil {
			t.Fatalf("%s: NewVeneraSource: %v", tc.name, err)
		}
		got := src.Meta().SiteURL
		_ = src.Close()
		if got != tc.want {
			t.Errorf("%s: SiteURL = %q, want %q", tc.name, got, tc.want)
		}
	}

	// 2. Verify cURL Cookie + User-Agent extraction, root-domain seeding (CDN subdomains),
	//    no-account Cloudflare bypass, explicit UA override preservation, and persistence.
	var seenUA, seenExplicitUA, seenCookie string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/default-ua":
			seenUA = r.Header.Get("User-Agent")
			seenCookie = r.Header.Get("Cookie")
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/explicit-ua":
			seenExplicitUA = r.Header.Get("User-Agent")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfScript := fmt.Sprintf(`
class CFOnlySource extends ComicSource {
  name = "CF Only"
  key = "cf_only"
  url = "https://raw.githubusercontent.com/venera-app/venera-configs/main/baozi.js"
  baseUrl = "https://www.baozimh.com"
  search = {
    load: async () => {
      await Network.get(%q + "/default-ua");
      await Network.get(%q + "/explicit-ua", { "User-Agent": "ExplicitScriptUA/2.0" });
      return { comics: [], maxPage: 1 };
    }
  }
}
`, srv.URL, srv.URL)

	accScript := `
class CheckStatusSource extends ComicSource {
  name = "Check Status"
  key = "check_status"
  baseUrl = "https://www.baozimh.com"
  account = {
    loginWithWebview: {
      url: "https://www.baozimh.com/login",
      checkStatus: async (url, title) => {
        const cks = Network.getCookies("https://baozimh.com/");
        return cks.some((c) => c.name === "session" && c.value === "valid-user");
      }
    }
  }
}
`

	mgrDir := t.TempDir()
	mgr := NewManager(mgrDir, "")
	ctx := context.Background()

	if _, err := mgr.InstallSourceScript(cfScript, "", "", true); err != nil {
		t.Fatalf("install cf_only: %v", err)
	}
	if _, err := mgr.InstallSourceScript(accScript, "", "", true); err != nil {
		t.Fatalf("install check_status: %v", err)
	}

	curlCmd := `curl 'https://www.baozimh.com/comic/onepiece' \
  -H 'accept: text/html' \
  -H 'cookie: cf_clearance=cf_token_abc; __cf_bm=bm_xyz' \
  -H 'User-Agent: Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) CFTest/131.0'`

	// Source without account block must succeed with cURL import & extract UA automatically.
	if err := mgr.SourceImportWebCookies(ctx, "cf_only", "", curlCmd, ""); err != nil {
		t.Fatalf("SourceImportWebCookies(cf_only): %v", err)
	}
	cfSrc, _ := mgr.sourceByKey("cf_only")
	if gotUA := cfSrc.net.WebUserAgent(); gotUA != "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) CFTest/131.0" {
		t.Fatalf("extracted WebUserAgent = %q", gotUA)
	}
	// Verify root-domain + CDN subdomain cookie matching.
	for _, probeURL := range []string{
		"https://www.baozimh.com/comic/onepiece",
		"https://baozimh.com/api",
		"https://static-tw.baozimh.com/cover/1.jpg",
	} {
		u, _ := url.Parse(probeURL)
		hdr := cfSrc.net.cookies.CookieHeader(u)
		if !strings.Contains(hdr, "cf_clearance=cf_token_abc") {
			t.Fatalf("CookieHeader(%s) = %q, missing cf_clearance", probeURL, hdr)
		}
	}

	// Verify localhost cookie + persisted web UA used by Network.get unless script overrides UA.
	if err := mgr.SourceImportWebCookies(ctx, "cf_only", srv.URL, "local_cf=ok1", ""); err != nil {
		t.Fatalf("SourceImportWebCookies(localhost): %v", err)
	}
	if _, err := mgr.Search(ctx, "q", "cf_only", 1); err != nil {
		t.Fatalf("Search(cf_only): %v", err)
	}
	if seenUA != "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) CFTest/131.0" {
		t.Fatalf("default-ua received %q, want saved webUserAgent", seenUA)
	}
	if seenExplicitUA != "ExplicitScriptUA/2.0" {
		t.Fatalf("explicit-ua received %q, want ExplicitScriptUA/2.0", seenExplicitUA)
	}
	if !strings.Contains(seenCookie, "local_cf=ok1") {
		t.Fatalf("default-ua Cookie = %q, missing local_cf=ok1", seenCookie)
	}

	// Verify account.loginWithWebview.checkStatus refreshes SignedIn accurately without wiping CF cookies.
	if err := mgr.SourceImportCookies(ctx, "check_status", "Cookie: cf_clearance=cf_only_val"); err != nil {
		t.Fatalf("SourceImportCookies(cf only): %v", err)
	}
	accSrc, _ := mgr.sourceByKey("check_status")
	if accSrc.Meta().SignedIn {
		t.Fatal("expected SignedIn == false when checkStatus returns false")
	}
	if u, _ := url.Parse("https://static-tw.baozimh.com/img.jpg"); !strings.Contains(accSrc.net.cookies.CookieHeader(u), "cf_clearance=cf_only_val") {
		t.Fatal("CF cookie should remain in jar even when checkStatus returns false")
	}

	if err := mgr.SourceImportWebCookies(ctx, "check_status", "https://www.baozimh.com/", "session=valid-user", "CustomWebViewUA/1.0"); err != nil {
		t.Fatalf("SourceImportWebCookies(valid): %v", err)
	}
	if !accSrc.Meta().SignedIn {
		t.Fatal("expected SignedIn == true when checkStatus returns true")
	}

	// Reload Manager and confirm __mydouyin_web_ua persisted on disk!
	_ = mgr.Close()
	mgr2 := NewManager(mgrDir, "")
	defer mgr2.Close()
	cfSrc2, _ := mgr2.sourceByKey("cf_only")
	if gotUA := cfSrc2.net.WebUserAgent(); gotUA != "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) CFTest/131.0" {
		t.Fatalf("reloaded WebUserAgent = %q", gotUA)
	}
}

func TestInteractivePromptsInputCaptchaRetrySelectNoticesAndCancel(t *testing.T) {
	// Tiny 2x2 PNG bytes passed as Uint8Array to UI.showInputDialog.
	tiny := image.NewNRGBA(image.Rect(0, 0, 2, 2))
	tiny.SetNRGBA(0, 0, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, tiny); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	pngB64 := base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	script := fmt.Sprintf(`
class PromptTestSource extends ComicSource {
  name = "Prompt Source"
  key = "prompt_src"

  settings = {
    pickLine: {
      title: "Select Line",
      type: "callback",
      callback: async () => {
        const idx = await UI.showSelectDialog("选择线路", ["主线", "备线", "海外"], 1);
        this.saveData("selected_line", idx);
        UI.showDialog("切换完成", "线路=" + idx);
      }
    },
    exhaustRetry: {
      title: "Exhaust Retry",
      type: "callback",
      callback: async () => {
        const val = await UI.showInputDialog("严格校验", (v) => v === "OK" ? null : "请输入OK");
        this.saveData("exhaust_result", val === null ? "null" : val);
      }
    },
    cancelWait: {
      title: "Cancel Wait",
      type: "callback",
      callback: async () => {
        const val = await UI.showInputDialog("等待取消");
        this.saveData("cancel_result", val === null ? "cancelled" : val);
      }
    }
  }

  account = {
    login: async (user, pass) => {
      const imgBuf = Convert.decodeBase64(%q);
      const code = await UI.showInputDialog("请输入验证码", (val) => {
        if (val !== "8888") return "验证码必须为8888";
        return null;
      }, imgBuf);
      if (!code) throw new Error("captcha cancelled");
      this.saveData("captcha_code", code);
      UI.showMessage("登录成功:" + code);
    }
  }
}
`, pngB64)

	mgr := NewManager(t.TempDir(), "")
	defer mgr.Close()
	if _, err := mgr.InstallSourceScript(script, "", "", false); err != nil {
		t.Fatalf("install prompt_src: %v", err)
	}

	waitPrompt := func(t *testing.T, wantKind string) PromptRequest {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			for _, p := range mgr.PendingPrompts() {
				if p.Kind == wantKind {
					return p
				}
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %q prompt", wantKind)
		return PromptRequest{}
	}

	// 1. Concurrent login with PNG captcha + validator retry + UI.showMessage notice.
	loginDone := make(chan error, 1)
	go func() {
		loginDone <- mgr.SourceLogin(context.Background(), "prompt_src", "alice", "pw")
	}()

	p1 := waitPrompt(t, "input")
	if p1.SourceKey != "prompt_src" || p1.Title != "请输入验证码" || p1.Message != "" {
		t.Fatalf("unexpected initial prompt: %+v", p1)
	}
	if !strings.HasPrefix(p1.ImageDataURL, "data:image/png;base64,") {
		t.Fatalf("ImageDataURL = %q, want data:image/png;base64,...", p1.ImageDataURL)
	}
	if err := mgr.RespondPrompt(p1.ID, PromptReply{Value: "1234"}); err != nil {
		t.Fatalf("RespondPrompt(p1): %v", err)
	}

	// Validator should trigger retry prompt carrying error message.
	p2 := waitPrompt(t, "input")
	if p2.ID == p1.ID || p2.Message != "验证码必须为8888" {
		t.Fatalf("expected retry prompt with validator message, got %+v", p2)
	}
	if err := mgr.RespondPrompt(p2.ID, PromptReply{Value: "8888"}); err != nil {
		t.Fatalf("RespondPrompt(p2): %v", err)
	}

	if err := <-loginDone; err != nil {
		t.Fatalf("SourceLogin failed: %v", err)
	}
	peeked := mgr.PeekNotices()
	if len(peeked) == 0 || peeked[len(peeked)-1].Message != "登录成功:8888" {
		t.Fatalf("PeekNotices = %+v, want 登录成功:8888", peeked)
	}
	drained := mgr.DrainNotices("prompt_src")
	if len(drained) != 1 || len(mgr.PeekNotices()) != 0 {
		t.Fatalf("DrainNotices = %+v, remaining = %+v", drained, mgr.PeekNotices())
	}

	// 2. UI.showSelectDialog + UI.showDialog.
	selDone := make(chan error, 1)
	go func() {
		selDone <- mgr.RunSourceSettingCallback(context.Background(), "prompt_src", "pickLine")
	}()
	ps := waitPrompt(t, "select")
	if ps.Title != "选择线路" || ps.InitialIndex != 1 || len(ps.Options) != 3 || ps.Options[2] != "海外" {
		t.Fatalf("unexpected select prompt: %+v", ps)
	}
	if err := mgr.RespondPrompt(ps.ID, PromptReply{Index: 2}); err != nil {
		t.Fatalf("RespondPrompt(select): %v", err)
	}
	if err := <-selDone; err != nil {
		t.Fatalf("RunSourceSettingCallback(pickLine): %v", err)
	}
	selNotices := mgr.DrainNotices("prompt_src")
	if len(selNotices) != 1 || selNotices[0].Title != "切换完成" || selNotices[0].Message != "线路=2" {
		t.Fatalf("select notices = %+v", selNotices)
	}

	// 3. Exhaust validator max retries (1 initial + 3 retries = 4 prompts -> returns null).
	exhaustDone := make(chan error, 1)
	go func() {
		exhaustDone <- mgr.RunSourceSettingCallback(context.Background(), "prompt_src", "exhaustRetry")
	}()
	for attempt := 0; attempt < 4; attempt++ {
		pr := waitPrompt(t, "input")
		if attempt > 0 && pr.Message != "请输入OK" {
			t.Fatalf("attempt %d: expected validator message, got %+v", attempt, pr)
		}
		if err := mgr.RespondPrompt(pr.ID, PromptReply{Value: "WRONG"}); err != nil {
			t.Fatalf("RespondPrompt(attempt %d): %v", attempt, err)
		}
	}
	if err := <-exhaustDone; err != nil {
		t.Fatalf("exhaustRetry callback error: %v", err)
	}

	// 4. CancelPromptsForSource immediately resolves pending prompt as cancelled (null).
	cancelDone := make(chan error, 1)
	go func() {
		cancelDone <- mgr.RunSourceSettingCallback(context.Background(), "prompt_src", "cancelWait")
	}()
	_ = waitPrompt(t, "input")
	mgr.CancelPromptsForSource("prompt_src")
	if err := <-cancelDone; err != nil {
		t.Fatalf("cancelWait callback error: %v", err)
	}

	// 5. Context cancellation releases Ask immediately without leaving stale pending prompts.
	ctxTimeout, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	err := mgr.RunSourceSettingCallback(ctxTimeout, "prompt_src", "cancelWait")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded, got %v", err)
	}
	pending := mgr.PendingPrompts() // Ask drops it on its own goroutine
	for deadline := time.Now().Add(3 * time.Second); len(pending) != 0 && time.Now().Before(deadline); pending = mgr.PendingPrompts() {
		time.Sleep(5 * time.Millisecond)
	}
	if len(pending) != 0 {
		t.Fatalf("expected 0 pending prompts after ctx timeout, got %+v", pending)
	}
}

func TestPluginAdapterBrowseCatalogCategoryOptNAndExploreTab(t *testing.T) {
	script := `
class MultiFilterSource extends ComicSource {
  name = "Multi Filter"
  key = "multi_filter"

  explore = [
    {
      title: "Tab Zero",
      type: "multiPageComicList",
      load: async (page) => ({ comics: [new Comic({ id: "t0", title: "FromTab0" })], maxPage: 1 })
    },
    {
      title: "Tab One",
      type: "multiPageComicList",
      load: async (page) => ({ comics: [new Comic({ id: "t1", title: "FromTab1" })], maxPage: 1 })
    }
  ]

  category = {
    title: "Genres",
    parts: [{
      name: "Main",
      type: "fixed",
      categories: ["All", "Ranking"],
      categoryParams: ["p-all", "p-rank"],
      itemType: "category"
    }]
  }

  categoryComics = {
    optionList: [
      { label: "Region", options: ["-全部", "jp-日漫"], notShowWhen: ["Ranking"] },
      { label: "Sort", options: ["-id-最新", "hot-热门"], default: "-id", notShowWhen: ["Ranking"] },
      { label: "Period", options: ["day-日榜", "week-周榜"], showWhen: ["Ranking"] }
    ],
    load: async (cat, param, options, page) => ({
      comics: [new Comic({ id: "c1", title: cat + "|" + param + "|" + options.join(",") })],
      maxPage: 1
    })
  }
}
`
	mgr := NewManager(t.TempDir(), "")
	defer mgr.Close()
	if _, err := mgr.InstallSourceScript(script, "", "", false); err != nil {
		t.Fatalf("install: %v", err)
	}
	adapter := &PluginInstance{mgr: mgr}
	ctx := context.Background()

	// Explore tab 1 and out-of-bounds tab fallback to 0.
	p1, err := adapter.BrowseCatalog(ctx, plugin.BrowseQuery{Kind: "explore", Filters: map[string]string{"source": "multi_filter", "tab": "1"}})
	if err != nil || len(p1.Cards) != 1 || p1.Cards[0].Title != "FromTab1" {
		t.Fatalf("BrowseCatalog explore tab 1: err=%v cards=%+v", err, p1.Cards)
	}
	pOOB, err := adapter.BrowseCatalog(ctx, plugin.BrowseQuery{Kind: "explore", Filters: map[string]string{"source": "multi_filter", "tab": "99"}})
	if err != nil || len(pOOB.Cards) != 1 || pOOB.Cards[0].Title != "FromTab0" {
		t.Fatalf("BrowseCatalog explore tab OOB: err=%v cards=%+v", err, pOOB.Cards)
	}

	// Category "All" with opt0/opt1.
	cAll, err := adapter.BrowseCatalog(ctx, plugin.BrowseQuery{
		Kind:    "category",
		Filters: map[string]string{"source": "multi_filter", "category": "All", "opt0": "jp", "opt1": "hot"},
	})
	if err != nil || len(cAll.Cards) != 1 || cAll.Cards[0].Title != "All|p-all|jp,hot" {
		t.Fatalf("BrowseCatalog category All: err=%v cards=%+v", err, cAll.Cards)
	}

	// Category "Ranking" activates showWhen filter as opt0.
	cRank, err := adapter.BrowseCatalog(ctx, plugin.BrowseQuery{
		Kind:    "category",
		Filters: map[string]string{"source": "multi_filter", "category": "Ranking", "opt0": "week"},
	})
	if err != nil || len(cRank.Cards) != 1 || cRank.Cards[0].Title != "Ranking|p-rank|week" {
		t.Fatalf("BrowseCatalog category Ranking: err=%v cards=%+v", err, cRank.Cards)
	}
}

func makeTestPNG(t *testing.T, w, h int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestFetchImageWithoutHooksDoesNotReRunInit(t *testing.T) {
	pngBytes := makeTestPNG(t, 4, 4, color.NRGBA{R: 12, G: 34, B: 56, A: 255})
	var initHits atomic.Int32
	const concurrency = 6
	arrived := make(chan struct{}, concurrency)
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/init":
			initHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/img.png":
			arrived <- struct{}{}
			<-release
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(pngBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
class PlainImageSource extends ComicSource {
  name = "Plain Image"
  key = "plain_img"

  init() {
    this.ping()
  }

  async ping() {
    await Network.get(%q + "/init", {})
  }

  comic = {
    loadInfo: async (id) => ({ title: id, chapters: {} }),
    loadEp: async (id, ep) => ({ images: [] })
  }
}
`, srv.URL)

	src, err := NewVeneraSource(script, srv.URL, "", t.TempDir(), "", true, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	if got := initHits.Load(); got != 1 {
		t.Fatalf("after NewVeneraSource initHits = %d, want 1", got)
	}

	var wg sync.WaitGroup
	errs := make(chan error, concurrency)
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		thumb := i%2 == 0
		imgURL := srv.URL + "/img.png"
		if thumb {
			imgURL += "@x=0-2&y=0-2"
		}
		go func(isThumb bool, raw string) {
			defer wg.Done()
			data, ct, ferr := src.FetchImage(context.Background(), ImageTicket{
				SourceKey: "plain_img",
				ComicID:   "c1",
				ChapterID: "ep1",
				ImageKey:  raw,
				Thumb:     isThumb,
			})
			if ferr != nil {
				errs <- ferr
				return
			}
			if ct != "image/png" || !bytes.Equal(data, pngBytes) {
				errs <- fmt.Errorf("unexpected image ct=%q len=%d", ct, len(data))
			}
		}(thumb, imgURL)
	}

	for i := 0; i < concurrency; i++ {
		select {
		case <-arrived:
		case <-time.After(5 * time.Second):
			close(release)
			t.Fatalf("timed out waiting for concurrent image request %d/%d", i+1, concurrency)
		}
	}
	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	if got := initHits.Load(); got != 1 {
		t.Fatalf("initHits after %d concurrent FetchImage calls = %d, want 1", concurrency, got)
	}
}

func TestFetchImageWithStatelessHookReleasesWorkerBeforeDownload(t *testing.T) {
	pngBytes := makeTestPNG(t, 4, 4, color.NRGBA{R: 99, G: 88, B: 77, A: 255})
	var initHits atomic.Int32
	firstStarted := make(chan struct{}, 1)
	secondStarted := make(chan struct{}, 1)
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/init":
			initHits.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/p1.png":
			if r.Header.Get("X-Img-Token") != "secret-1" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			firstStarted <- struct{}{}
			<-release
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/p2.png":
			if r.Header.Get("X-Img-Token") != "secret-1" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			secondStarted <- struct{}{}
			<-release
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
class HeaderImageSource extends ComicSource {
  name = "Header Image"
  key = "hdr_img"

  init() {
    this.ping()
  }

  async ping() {
    await Network.get(%q + "/init", {})
  }

  comic = {
    onImageLoad: (url) => ({
      url: url,
      headers: { "X-Img-Token": "secret-1" }
    })
  }
}
`, srv.URL)

	src, err := NewVeneraSource(script, srv.URL, "", t.TempDir(), "", true, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	if got := initHits.Load(); got != 1 {
		t.Fatalf("after NewVeneraSource initHits = %d, want 1", got)
	}

	errs := make(chan error, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, ferr := src.FetchImage(context.Background(), ImageTicket{
			SourceKey: "hdr_img",
			ComicID:   "c1",
			ChapterID: "ep1",
			ImageKey:  srv.URL + "/p1.png",
		})
		if ferr != nil {
			errs <- ferr
		}
	}()

	select {
	case <-firstStarted:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for first image request")
	}

	// Start a second FetchImage while the first HTTP download is still in flight.
	// Because onImageLoad returned no JS callbacks, the worker should already be
	// back in the idle pool so no second worker (and no second init()) is spawned.
	wg.Add(1)
	go func() {
		defer wg.Done()
		_, _, ferr := src.FetchImage(context.Background(), ImageTicket{
			SourceKey: "hdr_img",
			ComicID:   "c1",
			ChapterID: "ep1",
			ImageKey:  srv.URL + "/p2.png",
		})
		if ferr != nil {
			errs <- ferr
		}
	}()

	select {
	case <-secondStarted:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for second image request")
	}

	close(release)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}

	if got := initHits.Load(); got != 1 {
		t.Fatalf("initHits across overlapping stateless-hook downloads = %d, want 1", got)
	}
}

func TestManagerDetailDeduplicatesConcurrentCalls(t *testing.T) {
	var detailHits atomic.Int32
	firstHit := make(chan struct{}, 2)
	release := make(chan struct{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/detail" {
			n := detailHits.Add(1)
			if n == 1 {
				firstHit <- struct{}{}
				<-release
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"title":"Dedup Comic","chapters":{"ep1":"Ch 1","ep2":"Ch 2"}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	script := fmt.Sprintf(`
class DedupSource extends ComicSource {
  name = "Dedup"
  key = "dedup"

  comic = {
    loadInfo: async (id) => {
      const res = await Network.get(%q + "/detail", {})
      const data = JSON.parse(res.body)
      return {
        title: data.title,
        chapters: data.chapters
      }
    }
  }
}
`, srv.URL)

	mgr := NewManager(t.TempDir(), "")
	defer mgr.Close()
	if _, err := mgr.InstallSourceScript(script, srv.URL, "", true); err != nil {
		t.Fatalf("install: %v", err)
	}
	adapter := &PluginInstance{mgr: mgr}
	compositeID := EncodeComicID("dedup", "c1")

	ctx := context.Background()
	var (
		wg     sync.WaitGroup
		det    plugin.WorkDetail
		detErr error
		eps    []plugin.EpisodeItem
		epsErr error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		det, detErr = adapter.Detail(ctx, compositeID)
	}()
	// Wait until the first Detail request is in flight so AllEpisodes overlaps it.
	select {
	case <-firstHit:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("timed out waiting for first detail request")
	}
	go func() {
		defer wg.Done()
		eps, epsErr = adapter.AllEpisodes(ctx, compositeID)
	}()
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()

	if detErr != nil {
		t.Fatalf("Detail: %v", detErr)
	}
	if epsErr != nil {
		t.Fatalf("AllEpisodes: %v", epsErr)
	}
	if det.Card.Title != "Dedup Comic" || len(eps) != 2 {
		t.Fatalf("unexpected result: title=%q eps=%d", det.Card.Title, len(eps))
	}
	if got := detailHits.Load(); got != 1 {
		t.Fatalf("detailHits for concurrent Detail+AllEpisodes = %d, want 1", got)
	}

	// Verify a live waiter still succeeds if the first caller cancels its context.
	ctx1, cancel1 := context.WithCancel(context.Background())
	var cancelHits atomic.Int32
	cancelFirstIn := make(chan struct{}, 1)
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := cancelHits.Add(1)
		if n == 1 {
			cancelFirstIn <- struct{}{}
			<-r.Context().Done()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"Recovered","chapters":{"ep1":"Ch 1"}}`))
	}))
	defer srv2.Close()

	script2 := fmt.Sprintf(`
class CancelRecoverSource extends ComicSource {
  name = "Cancel Recover"
  key = "cancel_recover"

  comic = {
    loadInfo: async (id) => {
      const res = await Network.get(%q + "/detail", {})
      return JSON.parse(res.body)
    }
  }
}
`, srv2.URL)
	if _, err := mgr.InstallSourceScript(script2, srv2.URL, "", true); err != nil {
		t.Fatalf("install script2: %v", err)
	}

	var (
		wg2  sync.WaitGroup
		err1 error
		det2 ComicDetail
		err2 error
	)
	wg2.Add(2)
	go func() {
		defer wg2.Done()
		_, err1 = mgr.Detail(ctx1, "cancel_recover", "c2")
	}()
	select {
	case <-cancelFirstIn:
	case <-time.After(5 * time.Second):
		cancel1()
		t.Fatal("timed out waiting for cancellable detail request")
	}
	go func() {
		defer wg2.Done()
		det2, err2 = mgr.Detail(context.Background(), "cancel_recover", "c2")
	}()
	time.Sleep(40 * time.Millisecond)
	cancel1()
	wg2.Wait()

	if !errors.Is(err1, context.Canceled) {
		t.Fatalf("caller 1 err = %v, want context.Canceled", err1)
	}
	if err2 != nil || det2.Title != "Recovered" {
		t.Fatalf("caller 2 = (%+v, %v), want Recovered", det2, err2)
	}
}

func TestPluginAdapterDetailPopulatesRecommendCovers(t *testing.T) {
	script := `
class RecCoverSource extends ComicSource {
  name = "Rec Cover"
  key = "rec_cover"

  comic = {
    loadInfo: async (id) => ({
      title: "Main Comic",
      cover: "https://cdn.example/main.jpg",
      chapters: { ep1: "Ch 1" },
      recommend: [
        { id: "r1", title: "Rec One", subTitle: "Author A", cover: "https://cdn.example/r1.jpg" },
        { id: "r2", title: "Rec No Cover", subTitle: "Author B" }
      ]
    })
  }
}
`
	mgr := NewManager(t.TempDir(), "")
	defer mgr.Close()
	if _, err := mgr.InstallSourceScript(script, "", "", false); err != nil {
		t.Fatalf("install: %v", err)
	}
	adapter := &PluginInstance{mgr: mgr}
	det, err := adapter.Detail(context.Background(), EncodeComicID("rec_cover", "main"))
	if err != nil {
		t.Fatalf("Detail: %v", err)
	}
	if len(det.Variants) != 2 {
		t.Fatalf("len(Variants) = %d, want 2", len(det.Variants))
	}
	tk, ok := DecodeComicImageURI(det.Variants[0].PosterURL)
	if !ok {
		t.Fatalf("Variants[0].PosterURL = %q, want valid comic-img:// URI", det.Variants[0].PosterURL)
	}
	if tk.SourceKey != "rec_cover" || tk.ComicID != "r1" || tk.ImageKey != "https://cdn.example/r1.jpg" || !tk.Thumb {
		t.Fatalf("decoded ticket = %+v", tk)
	}
	if det.Variants[1].PosterURL != "" {
		t.Fatalf("Variants[1].PosterURL = %q, want empty", det.Variants[1].PosterURL)
	}
}

func TestVeneraSourceIdleWorkerEviction(t *testing.T) {
	t.Parallel()

	const srcJS = `
class IdleEvictSource extends ComicSource {
  name = "Idle Evict";
  key = "idle_evict";
  version = "1.0.0";
  minAppVersion = "1.0.0";
  url = "https://example.com/idle.js";
  comic = {
    loadInfo: async (id) => ({ title: "Title-" + id, cover: "", chapters: { "1": "Ch1" } }),
    loadEp: async () => ({ images: [] }),
  };
}
`
	src, err := NewVeneraSource(srcJS, "https://example.com/idle.js", "", "", "", false, true)
	if err != nil {
		t.Fatalf("NewVeneraSource: %v", err)
	}
	defer src.Close()

	src.poolMu.Lock()
	src.idleTTL = 30 * time.Millisecond
	if len(src.idle) > 0 {
		src.armIdleTimerLocked(src.idleTTL)
	}
	src.poolMu.Unlock()

	if _, err := src.LoadInfo(context.Background(), "1"); err != nil {
		t.Fatalf("LoadInfo before eviction: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		src.poolMu.Lock()
		n := len(src.idle)
		src.poolMu.Unlock()
		if n == 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	src.poolMu.Lock()
	remaining := len(src.idle)
	src.poolMu.Unlock()
	if remaining != 0 {
		t.Fatalf("idle workers after TTL = %d, want 0", remaining)
	}

	det, err := src.LoadInfo(context.Background(), "2")
	if err != nil || det.Title != "Title-2" {
		t.Fatalf("LoadInfo after eviction = (%+v, %v), want Title-2", det, err)
	}
}
