package runtime

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// ErrGeodataRequired means the rendered config contains GEOSITE/GEOIP rules
// but no usable geodata directory was configured.
var ErrGeodataRequired = errors.New("runtime: geodata is required for GEOIP/GEOSITE rules")

type geoRequirements struct {
	geoip   bool
	geosite bool
}

// geodataRequirements scans the top-level rules for GEOIP/GEOSITE entries.
// Other fields and comments are ignored.
func geodataRequirements(base []byte) geoRequirements {
	var doc struct {
		Rules []string `yaml:"rules"`
	}
	if err := yaml.Unmarshal(base, &doc); err != nil {
		return geoRequirements{}
	}
	var req geoRequirements
	for _, rule := range doc.Rules {
		kind, _, _ := strings.Cut(rule, ",")
		switch strings.ToUpper(strings.TrimSpace(kind)) {
		case "GEOIP":
			req.geoip = true
		case "GEOSITE":
			req.geosite = true
		}
	}
	return req
}

// prepareGeodata links the requested geodata files into the Mihomo working
// directory. It fails fast (instead of letting Mihomo attempt a network
// download) when GEOIP/GEOSITE rules need data that is not provisioned.
func prepareGeodata(workDir, geodataDir string, base []byte) error {
	req := geodataRequirements(base)
	if !req.geoip && !req.geosite {
		return nil
	}
	if strings.TrimSpace(geodataDir) == "" {
		return fmt.Errorf("%w: set GATEWAY_GEODATA_DIR containing GeoSite.dat/GeoIP.dat", ErrGeodataRequired)
	}
	if req.geosite {
		if err := linkGeoFile(workDir, geodataDir, "GeoSite.dat", "geosite.dat"); err != nil {
			return fmt.Errorf("runtime: geosite data: %w", err)
		}
	}
	if req.geoip {
		if err := linkGeoFile(workDir, geodataDir, "GeoIP.dat", "geoip.dat"); err != nil {
			return fmt.Errorf("runtime: geoip data: %w", err)
		}
	}
	return nil
}

func linkGeoFile(workDir, geodataDir, canonical string, alternatives ...string) error {
	candidates := append([]string{canonical}, alternatives...)
	var source string
	for _, name := range candidates {
		path := filepath.Join(geodataDir, name)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			source = path
			break
		}
	}
	if source == "" {
		return fmt.Errorf("missing %s or %s in %s", canonical, strings.Join(alternatives, "/"), geodataDir)
	}
	absoluteSource, err := filepath.Abs(source)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", canonical, err)
	}
	source = absoluteSource
	target := filepath.Join(workDir, canonical)
	if err := os.Symlink(source, target); err == nil {
		return nil
	}
	// Windows/restricted filesystems may not allow symlinks. Copy instead.
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}
