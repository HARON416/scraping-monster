package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
)

func TestDOMExtraction(t *testing.T) {
	if os.Getenv("MAPSCRAPER_BROWSER_TEST") == "" {
		t.Skip("set MAPSCRAPER_BROWSER_TEST=1 to run browser integration test")
	}
	chrome, found := launcher.LookPath()
	if !found {
		t.Fatal("Chrome or Chromium not found")
	}
	l := launcher.New().Bin(chrome).Headless(true).NoSandbox(true).UserDataDir(t.TempDir())
	url, err := l.Launch()
	if err != nil {
		t.Fatal(err)
	}
	browser := rod.New().ControlURL(url)
	if err := browser.Connect(); err != nil {
		l.Kill()
		t.Fatal(err)
	}
	defer browser.Close()
	page, err := browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
	if err != nil {
		t.Fatal(err)
	}
	input := `<div id="search"><div data-ssid="lcl-place-tile" data-ludocid="123"><span role="heading">汽车 <b>販売</b></span><a href="/searchviewer/10">Photo</a></div><div data-ssid="lcl-place-tile"><span role="heading">Missing</span></div><div data-ssid="lcl-place-tile" data-ludocid="456"><span role="heading">سيارات</span></div></div>`
	if err := page.SetDocumentContent(input); err != nil {
		t.Fatal(err)
	}
	got, err := readBusinesses(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "汽车 販売" || got[0].URL != "https://www.google.com/maps?cid=123" || got[1].Name != "سيارات" {
		t.Fatalf("unexpected results: %+v", got)
	}
	if err := page.SetDocumentContent(`<div id="search"><div id="pv-/g/1example" role="button"><div role="heading">Автомобили</div></div></div>`); err != nil {
		t.Fatal(err)
	}
	got, err = readBusinesses(page)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].URL != "https://www.google.com/maps/place/%D0%90%D0%B2%D1%82%D0%BE%D0%BC%D0%BE%D0%B1%D0%B8%D0%BB%D0%B8/data=!4m2!3m1!1s/g/1example" {
		t.Fatalf("unexpected live-layout result: %+v", got)
	}
	if err := page.SetDocumentContent(`<div data-viewer-type="10"><h2>Missing details</h2><div data-option-type="6"><span jsname="eSHGZ">Ongeza simu</span></div><div data-option-type="7"><span jsname="eSHGZ">Add website</span></div></div>`); err != nil {
		t.Fatal(err)
	}
	missing, err := readDetails(page, "Missing details")
	if err != nil {
		t.Fatal(err)
	}
	if missing == nil || missing.Phone != "" || missing.Website != "" || missing.Address != "" || missing.Hours != "" {
		t.Fatalf("unexpected missing values: %+v", missing)
	}
	jsonData, err := json.Marshal(missing)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jsonData), `"website":""`) || !strings.Contains(string(jsonData), `"phone":""`) {
		t.Fatalf("missing empty fields: %s", jsonData)
	}

	if path := os.Getenv("MAPSCRAPER_CARD_FIXTURE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := page.SetDocumentContent(string(data)); err != nil {
			t.Fatal(err)
		}
		card, err := readDetails(page, "Kelowna Chevrolet")
		if err != nil {
			t.Fatal(err)
		}
		if card == nil || !strings.Contains(card.Address, "2350") || !strings.Contains(card.Phone, "236-301-4152") || !strings.Contains(card.Website, "kelownachev.com") || card.Category != "Chevrolet dealer" {
			t.Fatalf("unexpected card: %+v", card)
		}
	}

	if path := os.Getenv("MAPSCRAPER_FIXTURE"); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := page.SetDocumentContent(string(data)); err != nil {
			t.Fatal(err)
		}
		got, err = readBusinesses(page)
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 20 || got[0].Name != "Kelowna Chevrolet" || got[19].Name != "Victoria Hyundai" {
			t.Fatalf("unexpected fixture results: %+v", got)
		}
	}
}
