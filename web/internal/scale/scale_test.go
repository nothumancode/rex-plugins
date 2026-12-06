package scale

import (
	"testing"

	"rex-plugins/web/internal/config"
)

func TestChoose(t *testing.T) {
	cfg := config.Scale{
		Clients:   map[string]float64{"studio": 1.25},
		Platforms: map[string]float64{"windows": 1.5},
	}
	cases := []struct {
		cfg  config.Scale
		v    Viewer
		want float64
	}{
		{cfg, Viewer{Label: "studio", Platform: "macos"}, 1.25},
		{cfg, Viewer{Label: "pc", Platform: "windows", CellHeight: 40}, 1.5},
		{config.Scale{Default: 3}, Viewer{Platform: "ios"}, 3},
		{config.Scale{}, Viewer{Platform: "ios"}, 3},
		{config.Scale{}, Viewer{Platform: "ios", CellHeight: 64}, 3}, // an iPhone, as Rex reports it
		{config.Scale{}, Viewer{Platform: "ios", CellHeight: 38}, 2}, // an iPad
		// A remote Mac can't be asked, so its cells tell.
		{config.Scale{}, Viewer{Platform: "macos", CellHeight: 29}, 1},
		{config.Scale{}, Viewer{Platform: "macos", CellHeight: 34}, 2},
		{config.Scale{}, Viewer{}, 1},
	}
	for _, c := range cases {
		if got, why := Choose(c.cfg, c.v); got != c.want {
			t.Errorf("Choose(%+v, %+v) = %v (%s), want %v", c.cfg, c.v, got, why, c.want)
		}
	}
}
