package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Alert channels that only hear about some services
func TestChannelForSomeServices(t *testing.T) {
	a := newAPI(t, "uptimehub_api_scope")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	receiver := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer receiver.Close()
	shop, wiki := models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com", GroupName: "Store"}, models.Service{Name: "Wiki", Type: "http", URL: "https://wiki.example.com"}
	for _, svc := range []*models.Service{&shop, &wiki} {
		if err := a.db.Create(svc).Error; err != nil {
			t.Fatal(err)
		}
	}
	type body = map[string]interface{}
	const path = "/api/admin/alerts/channels"
	channel := func(name string, more body) body {
		out := body{"name": name, "type": "discord", "config": body{"webhook_url": receiver.URL}}
		for key, value := range more {
			out[key] = value
		}
		return out
	}

	// What an older script sends
	var all, store models.NotificationChannel
	if code := a.do("POST", path, tok, channel("All", nil), &all); code != http.StatusCreated || all.OnlyGroups == nil || all.OnlyServices == nil || !all.HearsEverything() {
		t.Fatalf("without a limit: %d %+v", code, all)
	}
	if code := a.do("POST", path, tok, channel("Store", body{"only_groups": []string{" Store "}}), &store); code != http.StatusCreated || !store.Hears(shop) || store.Hears(wiki) {
		t.Fatalf("a group: %d %+v", code, store)
	}
	for name, limit := range map[string]body{
		"a service that isn't there": {"only_services": []uuid.UUID{uuid.New()}},
		"a group without a name":     {"only_groups": []string{""}},
		"no ID":                      {"only_services": []string{"Shop"}},
	} {
		if code := a.do("POST", path, tok, channel("Bad", limit), nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}

	put := func(what string, change body, hearsShop, hearsWiki bool) {
		t.Helper()
		var got models.NotificationChannel
		if code := a.do("PUT", path+"/"+store.ID.String(), tok, change, &got); code != http.StatusOK {
			t.Fatalf("%s: %d", what, code)
		}
		if got.Hears(shop) != hearsShop || got.Hears(wiki) != hearsWiki {
			t.Errorf("%s: %+v", what, got)
		}
	}
	put("what a request leaves out stays", body{"name": "Store team"}, true, false)
	put("a service too", body{"only_services": []uuid.UUID{wiki.ID}}, true, true)
	put("only the service", body{"only_groups": []string{}}, false, true)

	// A drill of a service reaches those that would hear about it
	drill := func(svc models.Service) int {
		t.Helper()
		var res dto.DrillResponse
		if code := a.do("POST", "/api/admin/alerts/drill", tok, body{"service_id": svc.ID}, &res); code != http.StatusOK || res.Channels == nil {
			t.Fatalf("drill: %d %+v", code, res)
		}
		return len(res.Channels)
	}
	if n := drill(shop); n != 1 {
		t.Errorf("%d channels took the drill of the shop, want 1", n)
	}
	if n := drill(wiki); n != 2 {
		t.Errorf("%d channels took the drill of the wiki, want 2", n)
	}

	// The last service of a channel goes: it must not hear about everything then
	if code := a.do("DELETE", "/api/admin/services/"+wiki.ID.String(), tok, nil, nil); code != http.StatusOK {
		t.Fatalf("delete: %d", code)
	}
	put("without its service", body{"name": "Store"}, false, true)
	put("the same limit again", body{"only_services": []uuid.UUID{wiki.ID}}, false, true)
	put("everything", body{"only_services": []uuid.UUID{}}, true, true)
}
