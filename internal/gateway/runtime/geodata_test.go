package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeodataRequirements(t *testing.T) {
	base := []byte("rules:\n  - GEOIP,CN,DIRECT\n  - GEOSITE,category-ads,REJECT\n  - MATCH,DIRECT\n")
	req := geodataRequirements(base)
	if !req.geoip || !req.geosite {
		t.Fatalf("requirements = %+v", req)
	}
	if req := geodataRequirements([]byte("rules:\n  - DOMAIN-SUFFIX,example.com,DIRECT\n")); req.geoip || req.geosite {
		t.Fatalf("non-geo requirements = %+v", req)
	}
}

func TestPrepareGeodataRequiresDirectory(t *testing.T) {
	err := prepareGeodata(t.TempDir(), "", []byte("rules:\n  - GEOSITE,category-ads,REJECT\n"))
	if err == nil || !strings.Contains(err.Error(), "GATEWAY_GEODATA_DIR") {
		t.Fatalf("missing geodata dir error = %v", err)
	}
}

func TestPrepareGeodataLinksFiles(t *testing.T) {
	geoDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(geoDir, "geosite.dat"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "GeoIP.dat"), []byte("i"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	base := []byte("rules:\n  - GEOIP,CN,DIRECT\n  - GEOSITE,category-ads,REJECT\n")
	if err := prepareGeodata(work, geoDir, base); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "GeoSite.dat")); err != nil {
		t.Fatalf("GeoSite.dat missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(work, "GeoIP.dat")); err != nil {
		t.Fatalf("GeoIP.dat missing: %v", err)
	}
}

func TestPrepareGeodataRelativeDirectory(t *testing.T) {
	root := t.TempDir()
	geoDir := filepath.Join(root, "geodata")
	if err := os.Mkdir(geoDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(geoDir, "GeoSite.dat"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	if err := prepareGeodata(work, "geodata", []byte("rules:\n  - GEOSITE,category-ads,REJECT\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(work, "GeoSite.dat")); err != nil {
		t.Fatalf("GeoSite.dat missing: %v", err)
	}
}

func TestPrepareGeodataMissingFile(t *testing.T) {
	work := t.TempDir()
	err := prepareGeodata(work, t.TempDir(), []byte("rules:\n  - GEOSITE,category-ads,REJECT\n"))
	if err == nil || !strings.Contains(err.Error(), "missing GeoSite.dat") {
		t.Fatalf("missing file error = %v", err)
	}
}
