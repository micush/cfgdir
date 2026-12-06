// Package backup keeps device configurations: it takes the devices to back up from the settings (added by hand) and/or from indir, pulls each device's full configuration
// with its own collector (SSH for the CLI platforms, the full-backup API of FortiOS, the XML API of PAN-OS, tmsh over SSH for BIG-IP), and stores every distinct version, unfiltered, in a
// folder that the file sync replicates to every node.
//
// Layout of the folder (Root):
//
//	<name>/<yyyy-mm-dd-hhmmss>.cfg   one version: the configuration as it was, named for the time it was first seen
//	<name>/status.json           the last run: when, which node, ok or the error
//	_cfgdir/settings.json                what to back up and how often
//	_cfgdir/creds.enc                    the logins (sealed): by the login name the device names (made by hand, or the one indir shows)
//
// A version is written only when the hash differs from the newest one, and a file is never changed after it is written, so two nodes
// can never write to the same file.  Which node pulls which device is decided by rendezvous hashing over the nodes that are up.
package backup
