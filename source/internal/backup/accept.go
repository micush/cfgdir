package backup

import (
	"fmt"
	"strings"
)

// Accept takes what indir sends (the tool backup_sync): the devices that have the tag "backup" there and the logins they use.  The list
// replaces the one indir sent before (the devices added by hand stay in the settings), the logins are added to the sealed ones under the
// same names, and both are written to the folder, so every node knows them.  A device of a platform that has no collector, or with a
// name that is not a folder name, is left out and said so.
func (s *Service) Accept(devs []Device, creds map[string]Cred) (accepted int, skipped []string, err error) {
	st, err := s.Store()
	if err != nil {
		return 0, nil, err
	}
	known := map[string]bool{}
	for _, p := range Platforms() {
		known[p] = true
	}
	var keep []Device
	for _, d := range devs {
		d.Platform = strings.ToLower(strings.TrimSpace(d.Platform))
		if d.Platform == "nios" { // indir's name for Infoblox
			d.Platform = "infoblox"
		}
		switch {
		case !nameRE.MatchString(d.Name) || reserved(d.Name):
			skipped = append(skipped, d.Name+": not a name a folder can have")
		case !known[d.Platform]:
			skipped = append(skipped, d.Name+": no backup for "+d.Platform)
		case strings.TrimSpace(d.Address) == "":
			skipped = append(skipped, d.Name+": no address")
		default:
			d.Source = "indir"
			keep = append(keep, d)
		}
	}
	if len(creds) > 0 {
		have, err := st.LoadCreds()
		if err != nil {
			return 0, nil, fmt.Errorf("the logins: %w", err)
		}
		for n, c := range creds {
			if n != "" && !strings.HasPrefix(n, "@") {
				if c.Enable == "" { // indir may not know it: what was entered here stays
					c.Enable = have[n].Enable
				}
				have[n] = c
			}
		}
		if err := st.SaveCreds(have); err != nil {
			return 0, nil, err
		}
	}
	if err := st.SaveInventory(keep); err != nil {
		return 0, nil, err
	}
	s.mu.Lock()
	s.inv, s.invErr, s.invAt = nil, "", s.env.Now()
	s.mu.Unlock()
	return len(keep), skipped, nil
}
