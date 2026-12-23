package services

import (
	"testing"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func ptr[T any](v T) *T { return &v }

func TestApplyAnnotations(t *testing.T) {
	svc := models.Service{Name: "shop/web", GroupName: "shop", CheckInterval: 30}
	if got := ApplyAnnotations(&svc, Annotations{}); got != nil {
		t.Fatalf("a service without annotations changed: %v", got)
	}

	asked := Annotations{Name: ptr("Web shop"), Interval: ptr(60), Public: ptr(true)}
	if got := ApplyAnnotations(&svc, asked); len(got) != 4 {
		t.Fatalf("columns = %v, want three settings and the note of them", got)
	}
	if svc.Name != "Web shop" || svc.GroupName != "shop" || svc.CheckInterval != 60 || !svc.IsPublic {
		t.Fatalf("service = %+v", svc)
	}

	// Changed by hand: that stays, also when another annotation changes
	svc.Name, svc.IsPublic = "Our shop", false
	if got := ApplyAnnotations(&svc, asked); got != nil {
		t.Fatalf("the same annotations changed something: %v", got)
	}
	asked.Interval = ptr(120)
	ApplyAnnotations(&svc, asked)
	if svc.Name != "Our shop" || svc.IsPublic || svc.CheckInterval != 120 {
		t.Fatalf("service = %+v", svc)
	}

	asked.Name = ptr("Shop")
	ApplyAnnotations(&svc, asked)
	if svc.Name != "Shop" {
		t.Fatalf("name = %q, want the changed annotation", svc.Name)
	}
}

func TestAnnotationsStopBeingPublic(t *testing.T) {
	svc := models.Service{}
	ApplyAnnotations(&svc, Annotations{Public: ptr(true)})
	ApplyAnnotations(&svc, Annotations{})
	if svc.IsPublic {
		t.Error("still public without the annotation that made it so")
	}

	// Published by hand, and never by an annotation
	svc = models.Service{IsPublic: true}
	ApplyAnnotations(&svc, Annotations{Name: ptr("x")})
	ApplyAnnotations(&svc, Annotations{})
	if !svc.IsPublic {
		t.Error("hid a service that somebody published by hand")
	}
}
