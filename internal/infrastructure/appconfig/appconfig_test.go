package appconfig

import "testing"

func TestDefaults(t *testing.T) {
	d := Defaults()
	if d.MaxSpans != 50_000 {
		t.Errorf("MaxSpans default = %d, want 50000", d.MaxSpans)
	}
	if d.OTLPBind != "127.0.0.1:4318" {
		t.Errorf("OTLPBind default = %q, want 127.0.0.1:4318", d.OTLPBind)
	}
	if d.CatalogMin != 100 {
		t.Errorf("CatalogMin default = %d, want 100", d.CatalogMin)
	}
}

func TestLoad_NoEnv_MatchesDefaults(t *testing.T) {
	// Clear potentially-leaked env vars from outer shell.
	for _, k := range []string{
		"TONYS_MAX_SPANS", "TONYS_OTLP_BIND", "TONYS_CATALOG_PATH",
		"TONYS_CATALOG_MIN", "TONYS_SIGNAL_STORE", "TAT_DEBUG",
	} {
		t.Setenv(k, "")
	}
	c := Load()
	d := Defaults()
	if c != d {
		t.Errorf("Load() without env != Defaults(): got %+v, want %+v", c, d)
	}
}

func TestLoad_MaxSpansOverride(t *testing.T) {
	t.Setenv("TONYS_MAX_SPANS", "12345")
	if got := Load().MaxSpans; got != 12345 {
		t.Errorf("MaxSpans = %d, want 12345", got)
	}
}

func TestLoad_BadInteger_FallsBackToDefault(t *testing.T) {
	t.Setenv("TONYS_CATALOG_MIN", "not-a-number")
	if got := Load().CatalogMin; got != 100 {
		t.Errorf("bad int should fall back to default 100, got %d", got)
	}
}

func TestLoad_DebugFlag(t *testing.T) {
	t.Setenv("TAT_DEBUG", "1")
	if !Load().DebugLogEnabled {
		t.Error("TAT_DEBUG=1 should enable debug log")
	}
}
