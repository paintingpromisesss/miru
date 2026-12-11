package server

import (
	"io/fs"
	"net/http"
	"sort"
	"strings"
)

type RulesDirEntry struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime string `json:"mod_time"`
}

func (s *Server) handleLocal(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, 405, "Method not allowed")
		return
	}
	snap, err := s.readSnapshot()
	if err != nil {
		writeError(w, 500, "Cannot read configuration")
		return
	}
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(200)
		return
	}

	providers := projectRuleProviders(snap.providers)
	var diskFiles []RulesDirEntry
	root, _ := s.openRuleCache()
	if root != nil {
		for i, p := range providers {
			if p.Type != "http" && p.Type != "file" {
				continue
			}
			file := s.cacheFileAt(root, p.Path)
			providers[i].CacheExists, providers[i].CacheSize = file.exists, file.size
		}
		_ = fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			name := strings.ToLower(d.Name())
			if !(strings.HasSuffix(name, ".mrs") || strings.HasSuffix(name, ".txt") || strings.HasSuffix(name, ".yaml")) {
				return nil
			}
			info, err := root.Lstat(p)
			if err != nil || !info.Mode().IsRegular() {
				return nil
			}
			diskFiles = append(diskFiles, RulesDirEntry{Name: p, Size: info.Size(), ModTime: info.ModTime().Format("2006-01-02 15:04:05")})
			return nil
		})
		_ = root.Close()
	}
	sort.Slice(diskFiles, func(i, j int) bool { return diskFiles[i].Name < diskFiles[j].Name })

	resp := map[string]interface{}{
		"rule_providers":      providers,
		"rules":               snap.rules,
		"rules_positional":    snap.rulesPositional,
		"revision":            revisionToken(snap.sourceDigest),
		"proxy_groups":        snap.groups,
		"routing_targets":     snap.targets,
		"mode":                s.mode,
		"proxy_group_entries": snap.groupEntries,
		"proxy_providers":     snap.proxyProviders,
		"discovered_proxies":  snap.targets,
		"applied_rule_sets":   snap.active,
		"quic_blocked":        snap.blocked,
		"global_quic_blocked": snap.global,
		"rules_dir":           s.rulesDir,
		"disk_files":          diskFiles,
		"config_path":         s.configPath,
		"mihomo_status":       s.checkMihomo(r.Context(), s.connectionFor(snap)),
	}

	writeJSON(w, http.StatusOK, resp)
}
