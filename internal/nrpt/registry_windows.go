package nrpt

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// AppliedRules returns all rules in the Group Policy NRPT store, which Windows uses when it exists.
func AppliedRules() ([]Rule, error) {
	return readRules(registry.LOCAL_MACHINE, PolicyPath)
}

// LocalRules returns all rules in the local NRPT store.
func LocalRules() ([]Rule, error) {
	return readRules(registry.LOCAL_MACHINE, LocalPath)
}

// PolicyStoreExists reports whether the Group Policy NRPT key exists, which makes Windows ignore local rules.
func PolicyStoreExists() (bool, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, PolicyPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, k.Close()
}

func readRules(root registry.Key, path string) ([]Rule, error) {
	base, err := registry.OpenKey(root, path, registry.ENUMERATE_SUB_KEYS)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer base.Close()

	ids, err := base.ReadSubKeyNames(0)
	if err != nil {
		return nil, fmt.Errorf("list %s: %w", path, err)
	}
	rules := make([]Rule, 0, len(ids))
	for _, id := range ids {
		r, err := readRule(base, id)
		if err != nil {
			return nil, fmt.Errorf("read %s\\%s: %w", path, id, err)
		}
		rules = append(rules, r)
	}
	return rules, nil
}

func readRule(base registry.Key, id string) (Rule, error) {
	k, err := registry.OpenKey(base, id, registry.QUERY_VALUE)
	if err != nil {
		return Rule{}, err
	}
	defer k.Close()

	r := Rule{ID: id}
	// DirectAccess-only and foreign rules may lack any of these values.
	if r.Namespaces, _, err = k.GetStringsValue("Name"); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return Rule{}, err
	}
	servers, _, err := k.GetStringValue("GenericDNSServers")
	if err != nil && !errors.Is(err, registry.ErrNotExist) {
		return Rule{}, err
	}
	r.Servers = splitServers(servers)
	if r.Comment, _, err = k.GetStringValue("Comment"); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return Rule{}, err
	}
	return r, nil
}

func splitServers(s string) []string {
	var out []string
	for _, f := range strings.Split(s, ";") {
		if f = strings.TrimSpace(f); f != "" {
			out = append(out, f)
		}
	}
	return out
}

func writeRule(root registry.Key, r Rule) error {
	k, _, err := registry.CreateKey(root, PolicyPath+`\`+r.ID, registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("create rule %s: %w", r.ID, err)
	}
	defer k.Close()

	// Same value set as the rules Windows itself honors in the Group Policy store.
	if err := errors.Join(
		k.SetDWordValue("Version", ruleVersion),
		k.SetStringsValue("Name", r.Namespaces),
		k.SetStringValue("GenericDNSServers", strings.Join(r.Servers, ";")),
		k.SetDWordValue("ConfigOptions", configGenericServers),
		k.SetStringValue("IPSECCARestriction", ""),
		k.SetStringValue("Comment", r.Comment),
	); err != nil {
		return fmt.Errorf("write rule %s: %w", r.ID, err)
	}
	return nil
}

// syncRules makes the managed rules under root exactly desired and never touches other rules.
func syncRules(root registry.Key, desired []Rule) (changed bool, err error) {
	existing, err := readRules(root, PolicyPath)
	if err != nil {
		return false, err
	}
	current := make(map[string]Rule)
	for _, r := range existing {
		if r.Managed() {
			current[r.ID] = r
		}
	}
	wanted := make(map[string]bool, len(desired))
	for _, r := range desired {
		wanted[r.ID] = true
	}

	removed := false
	for id := range current {
		if wanted[id] {
			continue
		}
		if err := registry.DeleteKey(root, PolicyPath+`\`+id); err != nil {
			return changed, fmt.Errorf("delete rule %s: %w", id, err)
		}
		changed, removed = true, true
	}
	for _, r := range desired {
		if cur, ok := current[r.ID]; ok && cur.Equal(r) {
			continue
		}
		if err := writeRule(root, r); err != nil {
			return changed, err
		}
		changed = true
	}
	if removed {
		if err := deleteIfEmpty(root, PolicyPath); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// deleteIfEmpty avoids leaving an empty policy key behind once the last rule is removed.
func deleteIfEmpty(root registry.Key, path string) error {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	info, err := k.Stat()
	k.Close()
	if err != nil {
		return fmt.Errorf("stat %s: %w", path, err)
	}
	if info.SubKeyCount > 0 || info.ValueCount > 0 {
		return nil
	}
	if err := registry.DeleteKey(root, path); err != nil {
		return fmt.Errorf("delete empty %s: %w", path, err)
	}
	return nil
}
