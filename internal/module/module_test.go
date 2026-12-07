package module

import (
	"reflect"
	"strings"
	"testing"
)

func TestRegistry(t *testing.T) {
	t.Run("categories", func(t *testing.T) {
		reg := NewRegistry()
		got := reg.Categories()
		want := []string{"01", "02", "03", "04", "05", "06", "07", "08", "09", "10", "11", "12", "13", "14", "15"}
		ids := make([]string, len(got))
		for i, c := range got {
			ids[i] = c.ID
		}
		if !reflect.DeepEqual(ids, want) {
			t.Fatalf("categories = %v, want %v", ids, want)
		}
		if len(reg.List()) != 0 {
			t.Fatalf("expected empty module list, got %v", reg.List())
		}
	})

	t.Run("register lookup and search", func(t *testing.T) {
		reg := NewRegistry()
		m1 := Module{ID: "recon/probe", Name: "Probe", Category: "recon", Description: "Host probe.", Status: StatusImplemented}
		m2 := Module{ID: "web-app/scan", Name: "Web Scan", Category: "web-app", Description: "HTTP check.", Status: StatusExperimental}
		for _, m := range []Module{m1, m2} {
			if err := reg.Register(m); err != nil {
				t.Fatal(err)
			}
		}
		if err := reg.Register(m1); err == nil {
			t.Fatal("accepted duplicate module ID")
		}
		if got, ok := reg.Lookup(m1.ID); !ok || !reflect.DeepEqual(got, m1) {
			t.Fatalf("Lookup = %#v, %v", got, ok)
		}
		if _, ok := reg.Lookup("recon/missing"); ok {
			t.Fatal("found missing module")
		}
		for query, wantID := range map[string]string{
			"recon/probe": "recon/probe",
			"probe":       "recon/probe",
			"Web App":     "web-app/scan",
			"04":          "web-app/scan",
		} {
			matches := reg.Search(query)
			if len(matches) != 1 || matches[0].ID != wantID {
				t.Errorf("Search(%q) = %#v, want %q", query, matches, wantID)
			}
		}
	})

	t.Run("select status enforcement", func(t *testing.T) {
		reg := NewRegistry()
		okMod := Module{ID: "recon/ok", Name: "OK", Category: "recon", Description: "Active.", Status: StatusImplemented}
		offMod := Module{ID: "recon/off", Name: "Off", Category: "recon", Description: "Inactive.", Status: StatusUnavailable}
		for _, m := range []Module{okMod, offMod} {
			if err := reg.Register(m); err != nil {
				t.Fatal(err)
			}
		}
		if err := reg.Select("recon/missing"); err == nil {
			t.Fatal("selected unregistered module")
		}
		if err := reg.Select(offMod.ID); err == nil {
			t.Fatal("selected unavailable module")
		}
		if err := reg.Select(okMod.ID); err != nil {
			t.Fatal(err)
		}
		if got, ok := reg.Selected(); !ok || got.ID != okMod.ID {
			t.Fatalf("Selected = %#v, %v", got, ok)
		}
		reg.Deselect()
		if _, ok := reg.Selected(); ok {
			t.Fatal("module remained selected after deselect")
		}
	})
}

func TestOptionValidation(t *testing.T) {
	minPort, maxPort := 1, 65535
	mod := Module{
		ID: "recon/dummy", Name: "Dummy", Category: "recon", Description: "Test module.", Status: StatusImplemented,
		Options: []Option{
			{Name: "TARGET", Description: "Target host.", Type: OptString, Layer: LayerStd, Required: true},
			{Name: "PORT", Description: "Port.", Type: OptInteger, Layer: LayerStd, Default: "443", Min: &minPort, Max: &maxPort},
			{Name: "MODE", Description: "Mode.", Type: OptEnum, Layer: LayerStd, Values: []string{"safe", "full"}},
			{Name: "OUTPUT", Description: "Output path.", Type: OptPath, Layer: LayerStd},
			{Name: "TOKEN", Description: "Auth token.", Type: OptString, Layer: LayerAdv, Sensitive: true},
			{Name: "FAST", Description: "Fast scan.", Type: OptBoolean, Layer: LayerAdv, Conflicts: []string{"SAFE"}},
			{Name: "SAFE", Description: "Safe scan.", Type: OptBoolean, Layer: LayerAdv},
		},
	}

	state := NewOptionState()
	if probs := ValidateState(mod, state); len(probs) == 0 || !strings.Contains(probs[0], "TARGET") {
		t.Fatalf("expected required TARGET error, got %v", probs)
	}

	for _, bad := range []struct {
		opt Option
		val string
	}{
		{mod.Options[1], "abc"},
		{mod.Options[1], "70000"},
		{mod.Options[2], "invalid"},
		{mod.Options[3], ""},
		{mod.Options[5], "maybe"},
	} {
		if err := ValidateValue(bad.opt, bad.val); err == nil {
			t.Errorf("ValidateValue(%s, %q) unexpectedly succeeded", bad.opt.Name, bad.val)
		}
	}

	state.Values["TARGET"] = "example.com"
	state.Values["FAST"] = "true"
	state.Values["SAFE"] = "true"
	if probs := ValidateState(mod, state); len(probs) == 0 || !strings.Contains(strings.Join(probs, " "), "FAST") {
		t.Fatalf("expected conflict error, got %v", probs)
	}
	state.Values["FAST"] = "false"
	if probs := ValidateState(mod, state); len(probs) != 0 {
		t.Fatalf("unexpected validation errors: %v", probs)
	}
}
