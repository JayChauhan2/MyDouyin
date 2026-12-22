package plugin

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestPreviewContractJSONAndJSBridge1279(t *testing.T) {
	t.Parallel()

	manifestJSON, err := json.Marshal(Manifest{
		ID:           "preview_demo",
		Name:         "PreviewDemo",
		Label:        "预览演示",
		Capabilities: []string{CapHome, CapCatalog, CapDetail},
		Entry:        "plugin.ts",
	})
	if err != nil {
		t.Fatal(err)
	}

	script := `
export function homeFeed() {
  return {
    sections: [{
      id: "hot",
      title: "热门",
      cards: [
        {
          id: "v-camel",
          title: "CamelCase 预览",
          poster_url: "https://cdn.example/c1.jpg",
          previewUrl: "https://cdn.example/p1.mp4",
          previewUrlKind: "mp4",
          previewHeaders: { Referer: "https://site.example/" },
          previewImages: ["https://cdn.example/f1.jpg", "https://cdn.example/f2.jpg"]
        },
        {
          id: "v-snake",
          title: "SnakeCase 预览",
          poster_url: "https://cdn.example/c2.jpg",
          preview_video: {
            url: "https://cdn.example/p2.m3u8",
            urlKind: "hls",
            durationSec: 12,
            headers: { "X-Token": "tok" }
          },
          preview_sprites: {
            urls: ["https://cdn.example/sheet1.jpg"],
            cols: 5,
            rows: 2,
            tileWidth: 160,
            tileHeight: 90,
            intervalSec: 5
          }
        },
        {
          id: "v-plain",
          title: "无预览",
          poster_url: "https://cdn.example/c3.jpg"
        }
      ]
    }]
  };
}

export function resolvePlayable(token: string) {
  if (token === "ep-sprite") {
    return {
      stream_url: "https://cdn.example/full.mp4",
      url_kind: "mp4",
      duration_sec: 120,
      storyboard: {
        urls: ["https://cdn.example/sb0.jpg", "https://cdn.example/sb1.jpg"],
        cols: 5,
        rows: 2,
        width: 160,
        height: 90,
        count: 12,
        intervalSec: 10,
        headers: { Referer: "https://sb.example/" }
      }
    };
  }
  if (token === "ep-frames") {
    return {
      stream_url: "https://cdn.example/full2.mp4",
      url_kind: "mp4",
      thumbnails: [
        { url: "https://cdn.example/t0.jpg", timeSec: 0 },
        { url: "https://cdn.example/t30.jpg", time_sec: 30 },
        { url: "https://cdn.example/t60.jpg", time: 60 }
      ]
    };
  }
  return {
    stream_url: "https://cdn.example/full3.mp4",
    url_kind: "mp4",
    lines: [{
      id: "l1",
      provider_id: "p1",
      label: "高清",
      url: "https://cdn.example/full3.mp4",
      url_kind: "mp4",
      previewSprites: {
        spec: "https://i.ytimg.com/sb/demo/storyboard3_L$L/$N.jpg?sqp=1|160#90#20#5#2#5000#M$M#sig1"
      }
    }]
  };
}
`

	reg, err := NewRegistry(RegistryOptions{
		PluginsDir:     filepath.Join(t.TempDir(), "plugins"),
		ProfileDir:     filepath.Join(t.TempDir(), "profile"),
		DisableBuiltin: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer reg.Close()

	if _, err := reg.Install(Bundle{
		ID:           "preview_demo",
		ManifestJSON: manifestJSON,
		Files:        map[string][]byte{"plugin.ts": []byte(script)},
	}); err != nil {
		t.Fatalf("install failed: %v", err)
	}
	inst, err := reg.Open("preview_demo")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = inst.Close() })

	ctx := context.Background()
	hf, err := inst.HomeFeed(ctx, "")
	if err != nil {
		t.Fatalf("HomeFeed failed: %v", err)
	}
	if len(hf.Sections) != 1 || len(hf.Sections[0].Cards) != 3 {
		t.Fatalf("unexpected cards: %+v", hf)
	}

	c1 := hf.Sections[0].Cards[0]
	pv1, ok := c1.EffectivePreviewVideo()
	if !ok || pv1.URL != "https://cdn.example/p1.mp4" || pv1.URLKind != "mp4" || pv1.Headers["Referer"] != "https://site.example/" {
		t.Fatalf("card1 preview video mismatch: %+v ok=%v", pv1, ok)
	}
	if imgs := c1.EffectivePreviewImages(); len(imgs) != 2 || imgs[1] != "https://cdn.example/f2.jpg" {
		t.Fatalf("card1 preview images mismatch: %+v", imgs)
	}

	c2 := hf.Sections[0].Cards[1]
	pv2, ok := c2.EffectivePreviewVideo()
	if !ok || pv2.URL != "https://cdn.example/p2.m3u8" || pv2.URLKind != "hls" || pv2.DurationSec != 12 || pv2.Headers["X-Token"] != "tok" {
		t.Fatalf("card2 preview video mismatch: %+v ok=%v", pv2, ok)
	}
	if c2.PreviewSprites == nil || c2.PreviewSprites.Cols != 5 || c2.PreviewSprites.Rows != 2 || c2.PreviewSprites.Width != 160 || c2.PreviewSprites.Height != 90 {
		t.Fatalf("card2 preview sprites mismatch: %+v", c2.PreviewSprites)
	}

	c3 := hf.Sections[0].Cards[2]
	if c3.HasHoverPreview() {
		t.Fatalf("card3 should not have hover preview: %+v", c3)
	}

	// 1) Sprite sheet storyboard on resolvePlayable
	st1, err := inst.ResolvePlayable(ctx, "ep-sprite", "")
	if err != nil {
		t.Fatalf("resolve ep-sprite failed: %v", err)
	}
	ps1 := st1.EffectivePreviewSprites()
	if ps1 == nil || ps1.Headers["Referer"] != "https://sb.example/" {
		t.Fatalf("ep-sprite preview sprites missing: %+v", ps1)
	}
	fr1 := ps1.ToMediaFrames(2 * time.Minute)
	if fr1 == nil {
		t.Fatal("ToMediaFrames returned nil for sprite sheet")
	}
	u, x, y, w, h, ok := fr1.At(110 * time.Second)
	if !ok || u != "https://cdn.example/sb1.jpg" || x != 160 || y != 0 || w != 160 || h != 90 {
		t.Fatalf("fr1.At(110s) = (%q, %d, %d, %d, %d, %v), want sb1.jpg @(160,0,160,90)", u, x, y, w, h, ok)
	}

	// 2) Timestamped standalone frame array on resolvePlayable
	st2, err := inst.ResolvePlayable(ctx, "ep-frames", "")
	if err != nil {
		t.Fatalf("resolve ep-frames failed: %v", err)
	}
	ps2 := st2.EffectivePreviewSprites()
	if ps2 == nil || len(ps2.Frames) != 3 {
		t.Fatalf("ep-frames preview sprites mismatch: %+v", ps2)
	}
	if ps2.ToMediaFrames(90*time.Second) != nil {
		t.Fatal("unsized frames should return nil from ToMediaFrames and resolve via WholeFrameURLAt")
	}
	if fu, ok := ps2.WholeFrameURLAt(45*time.Second, 90*time.Second); !ok || fu != "https://cdn.example/t30.jpg" {
		t.Fatalf("WholeFrameURLAt(45s) = (%q, %v), want t30.jpg", fu, ok)
	}
	if fu, ok := ps2.WholeFrameURLAt(75*time.Second, 90*time.Second); !ok || fu != "https://cdn.example/t60.jpg" {
		t.Fatalf("WholeFrameURLAt(75s) = (%q, %v), want t60.jpg", fu, ok)
	}

	// 3) Line-level storyboard spec fallback
	st3, err := inst.ResolvePlayable(ctx, "ep-line", "")
	if err != nil {
		t.Fatalf("resolve ep-line failed: %v", err)
	}
	ps3 := st3.EffectivePreviewSprites()
	if ps3 == nil {
		t.Fatal("line-level previewSprites missing")
	}
	fr3 := ps3.ToMediaFrames(100 * time.Second)
	if fr3 == nil {
		t.Fatal("storyboard spec ToMediaFrames returned nil")
	}
	if u3, x3, y3, w3, h3, ok := fr3.At(55 * time.Second); !ok || u3 == "" || w3 != 160 || h3 != 90 || x3 != 160 || y3 != 0 {
		t.Fatalf("fr3.At(55s) = (%q, %d, %d, %d, %d, %v)", u3, x3, y3, w3, h3, ok)
	}
}

func TestPreviewSpritesValidationAndTimesMapping1279(t *testing.T) {
	t.Parallel()

	// Bilibili-style leading sentinel 0 in times_sec
	ps := &PreviewSprites{
		URLs:     []string{"https://cdn.example/v0.jpg"},
		Cols:     4,
		Rows:     2,
		Width:    160,
		Height:   90,
		TimesSec: []float64{0, 0, 10, 25, 45, 70, 95, 120, 150},
	}
	fr := ps.ToMediaFrames(0)
	if fr == nil {
		t.Fatal("expected valid frames for times_sec")
	}
	if u, x, y, _, _, ok := fr.At(30 * time.Second); !ok || u != "https://cdn.example/v0.jpg" || x != 320 || y != 0 {
		t.Fatalf("At(30s) = (%q, %d, %d, %v), want (v0.jpg, 320, 0, true)", u, x, y, ok)
	}

	// Oversized sheet rejected cleanly
	tooBig := &PreviewSprites{
		URL:         "https://cdn.example/huge.jpg",
		Cols:        100,
		Rows:        100,
		Width:       200,
		Height:      200,
		IntervalSec: 5,
	}
	if tooBig.ToMediaFrames(time.Minute) != nil {
		t.Fatal("oversized sprite sheet should be rejected")
	}

	// Uniform spread over video duration when interval is omitted
	spread := &PreviewSprites{
		URL:    "https://cdn.example/spread.jpg",
		Cols:   2,
		Rows:   2,
		Width:  160,
		Height: 90,
	}
	frSpread := spread.ToMediaFrames(40 * time.Second)
	if frSpread == nil {
		t.Fatal("expected uniform-spread frames")
	}
	if _, x, y, _, _, ok := frSpread.At(25 * time.Second); !ok || x != 0 || y != 90 {
		t.Fatalf("spread At(25s) = (%d, %d, %v), want (0, 90, true)", x, y, ok)
	}
}
