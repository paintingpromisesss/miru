package server

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"time"
)

const nikkiSettingsQuery = `
import { cursor } from 'uci';
const c = cursor();
if (!c.load('nikki')) exit(1);
const app = c.get_all('nikki', 'config');
const mixin = c.get_all('nikki', 'mixin');
if (!app || !mixin) exit(1);
printf('%J', [app.core_only, mixin.mixin_file_content, mixin.rule]);
`

func (s *Server) preflightNikki(ctx context.Context) error {
	if s.mode != "nikki" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ucode", "-e", nikkiSettingsQuery).Output()
	if err != nil {
		return fmt.Errorf("Nikki preflight: cannot read UCI config and mixin settings")
	}
	var settings []json.RawMessage
	if err := json.Unmarshal(out, &settings); err != nil || len(settings) != 3 {
		return fmt.Errorf("Nikki preflight: invalid UCI settings response")
	}
	for i, check := range []struct {
		key, fix string
		wantOn   bool
	}{
		{"nikki.config.core_only", "must be disabled", false},
		{"nikki.mixin.mixin_file_content", "must be enabled", true},
		{"nikki.mixin.rule", "must be disabled (generated rules override mixin rules)", false},
	} {
		var value *string
		if err := json.Unmarshal(settings[i], &value); err != nil {
			return fmt.Errorf("Nikki preflight: invalid value for %s", check.key)
		}
		on := false
		if value != nil {
			switch {
			case *value == "1":
				on = true
			case *value == "0":
			case i == 2: // Nikki's UCI rule generator uses 0/1, not OpenWrt shell booleans.
				return fmt.Errorf("Nikki preflight: invalid value for %s", check.key)
			default:
				switch *value {
				case "on", "true", "yes", "enabled":
					on = true
				case "off", "false", "no", "disabled":
				default:
					return fmt.Errorf("Nikki preflight: invalid value for %s", check.key)
				}
			}
		}
		if on != check.wantOn {
			return fmt.Errorf("Nikki preflight: %s %s", check.key, check.fix)
		}
	}
	return nil
}
