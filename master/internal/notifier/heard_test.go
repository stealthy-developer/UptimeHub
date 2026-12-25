package notifier

import (
	"testing"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestHeard(t *testing.T) {
	shop, cart := models.Service{ID: uuid.New(), Name: "shop", GroupName: "Shop"}, models.Service{ID: uuid.New(), Name: "cart", GroupName: "Shop"}
	wiki := models.Service{ID: uuid.New(), Name: "wiki"}
	everything := models.NotificationChannel{Name: "everything"}
	group := models.NotificationChannel{Name: "group", OnlyGroups: models.StringList{"Shop"}}
	one := models.NotificationChannel{Name: "one", OnlyServices: models.UUIDArray{wiki.ID}}
	gone := models.NotificationChannel{Name: "gone", OnlyServices: models.UUIDArray{uuid.Nil}}
	all := []models.NotificationChannel{everything, group, one, gone}

	for _, tt := range []struct {
		channel models.NotificationChannel
		svcs    []models.Service
		want    int // services; -1 when it gets no alert
	}{
		{everything, []models.Service{shop, cart, wiki}, 3},
		{group, []models.Service{shop, cart, wiki}, 2},
		{one, []models.Service{shop, cart, wiki}, 1},
		{one, []models.Service{shop, cart}, -1},
		{gone, []models.Service{shop, cart, wiki}, -1},
		// A service without a group is in none, also not in one without a name
		{models.NotificationChannel{OnlyGroups: models.StringList{""}}, []models.Service{wiki}, -1},
		// About UptimeHub itself
		{everything, nil, 0},
		{group, nil, -1},
	} {
		heard, ok := Heard(tt.channel, all, tt.svcs)
		if ok != (tt.want >= 0) || (ok && len(heard) != tt.want) {
			t.Errorf("%s hears about %d of %d services, %v, want %d", tt.channel.Name, len(heard), len(tt.svcs), ok, tt.want)
		}
	}
	// With nobody who hears about everything, all hear about UptimeHub itself
	if _, ok := Heard(group, []models.NotificationChannel{group, one}, nil); !ok {
		t.Error("nobody hears that UptimeHub has a problem")
	}
}
