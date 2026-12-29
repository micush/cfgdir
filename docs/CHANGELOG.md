# Changelog

## [v78] - 2026-12-29 — Contents first in the README

### Changed
- README: the table of contents comes right after the introduction, before **Features**, and lists every section.

### Verified
- The order and the links of the table of contents, and the build for linux/amd64. No code changed.

## [v77] - 2026-12-29 — An alert rule that never fired is gone

### Removed
- The alert rule *Log pattern matched*. It came from LogDirector, and nothing here ever raised it. Configure ▸ Alerts never showed it; it was only in the list of rules the API gives. A configuration that has a setting of the rule still loads; the setting is ignored.

### Verified
- `gofmt`, `go vet`, `go test ./...` with a new test for a configuration that has a setting of the rule, and builds for linux/amd64, arm64, arm, 386 and riscv64.

## [v76] - 2026-12-29 — A list of the features in the README

### Added
- README: a **Features** section near the top, with everything ConfigDirector does in short lines, grouped, with links to the details.

### Verified
- The features against the program's menus, settings, alert rules, MCP tools and help; every link inside the README; `gofmt`, `go vet`, `go test ./...` and the builds for linux/amd64 and arm64. No code changed.

## [v75] - 2026-12-29 — Backups that do not happen

### Added
- Alert **Device backup overdue** (on, warning): devices have had no good backup for 48 hours (Configure ▸ Alerts), whatever the reason, also when the task *Back up the devices* is off or gone. One
  alert per node, which names the devices, the oldest first. With a schedule that comes round less often a device is overdue six hours after the run it missed.
- Alert **Device list not updating** (on, warning): the list of devices has not come from InsightDirector for two hours. New devices are not backed up meanwhile.

### Fixed
- On a node that waits for the passphrase the open alerts **Device backup failed** closed as if the backups had worked.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and both alerts with a running daemon.

## [v74] - 2026-12-28 — The sign-in box shakes everywhere

### Fixed
- The sign-in box did not shake after a wrong password in a browser that asks for less motion, as it does when the animations of the desktop are off. It shakes there too.

### Verified
- `gofmt`, `go vet`, the tests of the main package and of the web server, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome, with and
  without less motion asked for.

### Not verified
- Firefox.

## [v73] - 2026-12-28 — Where the sign-in page says it failed

### Changed
- *Login failed*, and what else the sign-in page has to say, is under the box and not in it. The box does not move when it comes.

### Verified
- `gofmt`, `go vet`, the tests of the main package and of the web server, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome.

## [v72] - 2026-12-28 — Login failed

### Changed
- A refused sign-in says **Login failed** and no more. The reason is in the log, as before.

### Verified
- `gofmt`, `go vet`, the tests of the main package and of the web server, builds for linux/amd64, arm64, arm, 386 and riscv64.

## [v71] - 2026-12-28 — Product names, the short ones

### Changed
- The short names of DNSDirector, NTPDirector and NetworkDirector, and those written with a space, are gone too: every text says the one name.

### Added
- The sign-in window shakes when the name or the password is wrong, but not where the system asks for less motion.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome.

## [v70] - 2026-12-28 — Product names

### Changed
- The products are called **DNSDirector**, **NTPDirector** and **NetworkDirector** everywhere, not by their longer names, older entries here included.

### Removed
- The line *Sign in with your system account* on the sign-in page.

### Verified
- `gofmt`, `go vet`, `go test ./...`, builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check`, and the sign-in page in Chrome.

## [v69] - 2026-12-27 — No secrets in the change summaries

### Fixed
- The one-line summary of a configuration change, in Operate ▸ History and in the log, could show a secret or the start of one: the LDAP bind
  password, a single sign-on client secret, the mail password or the address of a webhook in the alert settings. It now says only that it changed,
  and shows the host alone of a web address. Summaries and log lines kept from before are not rewritten.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. The summary itself in a unit test.

## [v68] - 2026-12-26 — Drag the charts back in time

### Added
- Drag a chart to the right to look further back, and to the left to come forward again. The range keeps its length and all charts of the page
  move together; the dates and a **Now** link stand beside the range. It stops at now and at the oldest numbers kept, and stays where it was
  left until Now or another range is picked. With Custom the two date fields move.
- Monitor ▸ Node. `/api/host` answers with `oldest`, of any node when it is the cluster's.
- Monitor ▸ MCP: the two charts, with the tiles and the tables. `GET /api/mcpusage?window=…&to=UNIX` is a window that ends then; the answer has
  `oldest`. The hours are kept for 8 days.

### Changed
- Monitor ▸ Node shows at most two charts to a line.
- Monitor ▸ Files ▸ traffic is not dragged: it already shows all it keeps (half an hour).

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0` vet; builds for linux/amd64, arm64, arm, 386 and riscv64. `node --check` and ESLint
  `no-undef` over the scripts.
- In Chromium with the daemon running and a PAM sign-in, on a wide screen in the dark theme, with made-up history given to the page: each page
  above dragged back, dragged forward to now, and brought back with Now.

### Not verified
- Touch screens; more than one node; weeks of real history.

## [v67] - 2026-12-24 — Ctrl-click a chevron: all of them

### Added
- Ctrl-click (⌘-click on a Mac) on a chevron opens or closes all of them: the headings of the sidebar, and the cards and lines of a page that
  fold. The one clicked says which way. The sidebar then keeps all headings open from page to page, until a heading is clicked without Ctrl.
- The arrows of the tree on the Backups page do the same: every folder, level by level, at most 500 at one time (each level is read from the
  server when it is opened). Ctrl-click a closed arrow again for the next 500.

### Verified
- `gofmt`, `go vet`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and tests; builds for linux/amd64, arm64, arm, 386 and riscv64
  (cross-builds have no PAM; only the native amd64 build does). `node --check` and ESLint `no-undef` over the scripts.
- In Chromium with the daemon running and a PAM sign-in: the sidebar, the cards of Configure ▸ Web GUI, and the tree with 13 folders.

### Not verified
- ⌘-click on a Mac; more than one node.

## [v66] - 2026-12-21 — A link from InsightDirector opens the device with nothing picked

### Fixed
- Right-click ▸ ConfigDirector in InsightDirector's Configs tab opens the device's versions with no version ticked and nothing
  compared. It used to tick the newest two and compare them at once. Opening a device from the list is as before.

## [v65] - 2026-12-21 — The console on the gateways' addresses, and a sign-in that holds on every node

### Added
- **The GUI is served on the gateways' addresses** (the VIPs, the further addresses and the anycast addresses), on the MCP port
  (443 by default) beside `/mcp`. The console is at `https://VIP/` and follows the address to whichever node answers it. It is on by
  default; **Configure ▸ Web GUI ▸ Also on the gateways' addresses** (`web.gateway_gui`, shared) turns it off, and those
  addresses then serve `/mcp` only, as before. The GUI's own port still refuses a connection that came in on a gateway address.
- **A sign-in holds on every node.** Signing in, signing out and using a session (at most once a minute) are told to the other
  nodes over the cluster's signed channel, and a node that is handed a cookie it does not know asks the others once before it
  shows the login page. Only the hash of the cookie travels. A node that takes a session over looks at the account again (group,
  directory) with its first request. Before, a move of the address to another node meant signing in again.

### Changed
- A checkbox setting that has a default of on and was never saved shows ticked (it showed unticked, and saving would have turned
  it off).

### Not verified
- Real failover of a VIP between hosts, anycast over BGP or OSPF, IPv6, single sign-on and LDAP across nodes, and an upgrade from
  v64 with the nodes on different versions (a node on v64 does not answer the session questions: a sign-in then holds on the nodes
  that have v65). A custom certificate should list the VIP's name, or the browser warns on it.
- Going back to v64 needs `gateway_gui` taken out of the configuration first.

## [v64] - 2026-12-17 — BFD by address family, for BGP and OSPF

### Changed
- **The BFD list on Configure ▸ Anycast ▸ BGP is IPv4, IPv6, Both or None** (was Yes or No): it picks which neighbors, by
  their address, get BFD. `--bfd` takes the same words; `yes` and `no` still work. A node set to No stays None, one set to
  Yes stays Both.
- **Configure ▸ Anycast ▸ OSPF has a BFD list too: IPv4 (OSPFv2), IPv6 (OSPFv3), Both or None.** BFD was always on; Both is
  the default. New `--ospf-bfd` takes the same words.
- A config set to IPv4 or IPv6 (either protocol), or OSPF set to None, is refused by older versions: set Both (BGP: Both or
  None) before going back.

### Fixed
- `--bgp` and `--ospf` commands that put a setting back to its default (`--bfd both`, a `-` value) saved it but printed the
  old value.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- Chromium on a live daemon with real PAM and FRR 8.4.4, started on a config with BGP BFD set to No: each choice on both tabs
  left just those BFD lines in FRR's running configuration; the CLI and the help panel.

### Not verified
- With a BGP or OSPF neighbor: no BFD session was brought up.

## [v63] - 2026-12-16 — A link can open one device's backups

### Added
- **The address `#backups/<device>` opens that device's versions** on Monitor ▸ Backups, after the sign-in when one is needed.
  InsightDirector's Configs tab links to it. A name that is not backed up leaves the list of devices; an address
  containing `#backups` alone behaves as before. A sign-in through single sign-on may drop the part after `#`.

### Verified
- gofmt, build, vet, race tests, vet and tests with cgo off, five cross-compiles, `node --check`.
- A live daemon with real PAM (member signs in; wrong password, a user outside the group and root are refused) and
  Chromium, light and dark, with the backup API's answers faked: the link opens the device after signing in and when
  already signed in; an unknown name and `#backups` show the list; `← Devices` returns to it.

### Not verified
- Against real stored backups, or through single sign-on.

## [v62] - 2026-12-08 — Enable password for IOS, IOS XE and EOS logins

### Added
- A login can hold an enable password (Configure ▸ Settings ▸ Backups ▸ Logins; `enable_password` in `backup_sync`). For an `ios`,
  `iosxe` or `eos` device whose login has one, the backup opens an interactive session, sends `enable` and the password only when the
  switch asks for it, then `terminal length 0` and `show running-config`. A login that already starts at `#` is not sent the password.
  Logins without one, and other platforms, work as before. Right-click a login to remove it.
- The password is sealed with the other logins, never shown again, and hidden in the daemon log and the MCP content log. A
  `backup_sync` that sends the login without it keeps the one stored.

### Fixed
- A switch that refuses `show running-config` at the `>` prompt now says that the login needs an enable password, not that the
  answer was cut off.
- Logins form: a value typed while the previous field was being saved was cleared without being saved.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles for linux
  amd64, arm64, arm, 386 and riscv64 (cgo off, so the PAM stub), `node --check` of the GUI scripts.
- A real daemon, the OpenSSH client and a local sshd whose login shell imitates IOS: no, wrong and right enable password, a sync
  without it, and no password in the logs, state or stored files.
- The Logins form in headless Chromium, light and dark, signed in through PAM.

### Not verified
- A real Cisco or Arista switch: the prompts and refusals are those of the stand-ins.
- A cluster. A node still on v61 does not use the enable password, and drops it if it saves a login: update every node first.
- Whether InsightDirector can send an enable password.

## [v61] - 2026-12-08 — Cisco IOS backups were cut off after "Building configuration..."

### Fixed
- IOS and IOS XE: the SSH input is now held open until the device ends the session. It was closed at once, and the switch
  could end the session before it had sent the configuration.
- What had arrived by then was stored as a good version. An IOS, IOS XE or EOS answer without an "end" line is now refused
  as cut off, and so is any SSH answer that ran out of time.

### Verified
- Tests with a stand-in ssh that behaves like the switch.

### Not verified
- Not run against the switch itself. The cause is inferred from the cut-off point and from how IOS treats the end of input.

## [v60] - 2026-12-08 — XML configurations are laid out for reading and comparing

### Fixed
- A PAN-OS configuration is one long line of XML, and was shown and compared that way: hard to read, and any change was the
  whole file. XML configurations are now indented when viewed or compared, on the Backups page and over MCP (so in indir's
  Configs tab too), including versions already stored. Only line breaks and indentation are added. The stored text, the
  download and the version hashes are unchanged.

### Verified
- Tests: same XML content before and after, non-XML and broken XML untouched, secrets still hidden in the indented text, the
  download unchanged. A 3 MB sample: 46 ms to indent, 0.2 s to compare.
- gofmt, build, vet, race and CGO-off tests; cross-builds for amd64, arm64, arm, 386, riscv64.

### Not verified
- Not run with a real PAN-OS configuration, nor looked at in a browser.

## [v59] - 2026-12-07 — The menu says Backup

### Changed
- Monitor ▸ Backups: the right-click item is "Backup", not "Back up". Help and README match.

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.

## [v58] - 2026-12-07 — Infoblox archive download

### Fixed
- The Infoblox database archive download did not send `Content-Type: application/force-download`, which Infoblox's download examples send. It does now. The file is also asked for as it is, never to be unpacked on the way.
- Asking the grid master to make the backup gave up after 3 minutes; it now waits as long as the archive run may (2 hours).
- A failed archive left the device marked only "ok" in the list. The list now also says "archive failed" (hover for why).

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.
- The stand-in grid now refuses a download without the header, and the archive still arrives byte for byte.

### Not verified
- No real grid master: that the missing header is why the archive never came is not confirmed.

## [v57] - 2026-12-07 — Back up takes the archive too

### Changed
- Back up and Back up all now (and `backup_run`) also take the database archive of an Infoblox or Technitium, in the background, unless the archive is set to never. Each counts toward the newest four kept (or the number set), so repeated runs push older archives out.

### Fixed
- The device page did not refresh, though it said it would show the archive when done. It now does, and says "Taking the archive…" meanwhile.

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.
- Test with a stand-in grid: Back up downloads an archive even when none is due.
- Script-level check in jsdom: the device page shows "Taking the archive…" and picks up the finished archive on its next poll.

### Not verified
- Not tried against a real grid or in a real browser.

## [v56] - 2026-12-07 — An Infoblox from indir is backed up; Backups rows use right-click

### Changed
- Monitor ▸ Backups: no buttons on the rows. Right-click a device ▸ Back up; right-click a version ▸ View or Download; right-click an archive ▸ Download.

### Fixed
- indir calls Infoblox `nios`; cfgdir knew only `infoblox`, so an Infoblox tagged for backup in indir was left out of what indir sent, and nothing showed it. `nios` is now taken as `infoblox`.

### Verified
- gofmt, build, vet, race and CGO-off tests pass; cross-builds for amd64, arm64, arm, 386, riscv64.
- New test: a `NIOS` device sent by indir is accepted and stored as `infoblox`.
- Script-level check of the Backups page in jsdom: no row buttons, the right-click menus show, Back up posts the device. Not looked at in a real browser.

### Not verified
- Not tried with a real indir or grid master.

## [v55] - 2026-12-07 — Nodes unlock themselves

### Changed
- A node no longer asks for the passphrase when it can read the copy the cluster already keeps (`_cfgdir/pass.enc`, sealed under the cluster secret): it makes its key from it and keeps it, also after the passphrase is changed on another node. Joining the cluster is now enough to open the device logins and sealed configurations. Anyone with the cluster secret and the folder could already read that copy.
- The prompt remains for a node with no copy that fits: a passphrase set before the copy was kept, or a change whose files have not all arrived yet.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles for linux amd64, arm64, arm, 386 and riscv64 (cgo off, so the PAM stub), `node --check` on the changed scripts. New test: a second node unlocks itself after the passphrase is set and after it is changed; the locked cases now remove the kept copy first.

### Not verified
- Not tried on a running cluster.

## [v54] - 2026-12-07 — A locked node can be unlocked from Settings ▸ Backups

### Fixed
- On a node that had not been given the passphrase, Configure ▸ Settings ▸ Backups showed only the error "enter it on the Backups page", with no box to enter it in (the box was on the main Backups page only). The tab now has the box and an Unlock button, and shows the settings once the passphrase is accepted.

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles for linux amd64, arm64, arm, 386 and riscv64 (cgo off, so the PAM stub). A jsdom test of the tab against a stand-in API: the box on a locked node, a wrong passphrase refused, the three tabs after the right one.

### Not verified
- Not tried against a running daemon in a real browser.

## [v53] - 2026-12-07 — Upload from URL cannot reach the node itself; TSIG key-file path

### Fixed
- Upload from URL blocked loopback and link-local addresses but not the node's own interface addresses, so a URL with one of them reached the node's own services. Every interface address (gateway and anycast addresses too) is now refused, and so is the AWS IPv6 metadata address `fd00:ec2::254`. Other private network addresses are still allowed.

### Changed
- A TSIG key-file path with `..` anywhere in it (or a NUL) is refused, when the setting is saved and when the key is read (CodeQL path-expression alert).

### Verified
- `gofmt -l .`, `go build`, `go vet ./...`, `go test -race -count=1 ./...`, `CGO_ENABLED=0` vet and test, cross-compiles for linux amd64, arm64, arm, 386 and riscv64 (cgo off, so the PAM stub), `node --check webui/help.js`. New tests for the blocked addresses and the key-file path.

### Not verified
- CodeQL was not run here. The network-request alert is expected to stay: fetching a typed address is the feature, and the check is made when connecting. No live fetch from a running node.

Newest first. Each release is a whole number. The entries from v1 to v37 are kept as they were written; where a later release moved something, the summary below says where it is now.

## Where things are now

- **Backups page** (first entry of the menu): the file browser on the root folder `/`. Backups are in `configs/<device>/<date-time>.cfg`, as plain text (sealed if encryption at rest is on); the backups' own files (settings, sealed logins, key) are in `configs/_cfgdir`, which is not listed.
- **Monitor ▸ Backups** lists the devices, their versions and last result, and has **Back up now**. **Monitor ▸ Files** shows the sync status of the folders.
- **Configure ▸ Settings ▸ Backups** has three tabs: Encryption, Devices (including devices added by hand) and Logins. The schedule is the task "Back up the devices" in Operate ▸ Scheduler.
- **Devices** come from indir, are added by hand, or both. **Logins** are always made here.
- Only the management GUI is served to people. The gateway addresses answer `/mcp` and nothing else.

## [v52] - 2026-12-07 — Technitium DNS Server

### Added
- Platform **technitium**, through the server's HTTP API. Each run stores a readable record: settings (sorted, indented JSON, without the start-up time that changes by itself), every zone as an RFC 1035 zone file (zones listed a page at a time, in order, with type and disabled; a zone that cannot be exported is noted), the block and allow lists, the DHCP scopes, and the installed apps by name and version. Secrets in it (TSIG shared secrets, passwords) are hidden in the MCP and Compare views.
- The server's own **backup zip** (`settings/backup`: authentication, cluster, web service, DNS and log settings, zones, allowed and blocked zones, apps, DHCP scopes; not the statistics, the query logs or the block list files), taken, kept, listed, downloaded and sealed exactly as the Infoblox archive (same settings: every week, 4 kept). Archives are now `.tar.gz` or `.zip` by platform.
- The login is an API token or a user name and a password (a session is opened for the run and closed again). Requests are POSTs with the parameters in the body, so the token is never in a URL. Port 5380 is plain HTTP, any other port (default 53443) HTTPS.

### Changed
- Settings ▸ Backups ▸ Devices: the archive settings are now headed "Infoblox and Technitium" and apply to both.

### Limits
- Written from Technitium's API documentation and tested against a simulated server only. The backup call needs the account to have Settings: Delete, as Technitium requires. Port 5380 sends the token and the backup in clear.

### Verified
- In a browser against a fake Technitium server: the record is stored, the archive is taken, listed and downloaded as a `.zip`.
- Go tests: the record (paging, order, a refused zone, nothing that changes by itself, repeatable), a token and a session login (opened once, closed once, the token only in the body), a wrong password and a wrong token, the archive (stored as `.zip`, sealed and read back, a refusal kept as the archive error while the text backup stands), masking of indented JSON.

## [v51] - 2026-12-07 — Infoblox

### Added
- Platform **infoblox** (a grid master, by the WAPI; the login is a user name and a password). Each run reads the grid's objects and stores a readable, sorted, one-object-per-line list (grid, members, zones, networks, ranges, fixed addresses, DHCP options and filters, admin groups, extensible attributes, and the DNS records). The newest WAPI version the grid offers is used, results are paged, a type the grid lacks or the login may not read is noted in the text and skipped, and a wrong login or an answer that is not an export fails the run. Secrets in it (keys, passwords, communities) are hidden in the MCP and Compare views like others.
- The **database archive** (`fileop getgriddata`, type BACKUP, then `downloadcomplete`): streamed to disk under a temporary name, refused if it is not a gzip file, kept in `<device>/archive/`. Taken by the scheduled run when due (every week by default; every day to every 30 days, or never), not by Back up now; **Archive the database now** on the device's page starts one in the background. The newest 4 are kept by default. A failed archive does not fail the text backup but shows on the device's page and raises **Device backup failed**.
- Settings ▸ Backups ▸ Devices: *Database archive* (how often), *Archives kept*, and *Leave the DNS records out of the export*.
- The device's page lists the archives with Download. The Files page and zip downloads give an archive as the platform made it.
- Encryption at rest covers archives: they are sealed in 1 MiB chunks (AES-256-GCM, each chunk tied to its place and the last one marked, so a cut file is refused), so a multi-gigabyte archive never needs to fit in memory. Turning encryption on or off, and a new passphrase, convert them like the configurations.

### Limits
- Written from Infoblox's WAPI documentation and tested against a simulated grid master only. The download address the grid returns is used for its path only; the request goes to the device's own address.
- An archive is copied to every node by the file sync, so each needs the disk.

### Verified
- In a browser against a fake grid master: the export is stored, the archive is taken from the device page, listed and downloaded as a gzip file. Back up now took an archive by mistake there; fixed, with a test.
- Go tests: the export (paging, order, big numbers, 400/403 types, wrong login, no records), the archive (taken once when due, not again, not by Back up now, failed download not stored, appliance told it is done, sealed and unsealed, re-sealed after a passphrase change), the chunked seal (sizes around the chunk, wrong key, wrong name, cut and flipped files), the download and zip of a sealed archive, masking.

## [v50] - 2026-12-07 — How many devices are backed up at once is a setting

### Added
- Settings ▸ Backups ▸ Devices: **Devices at once**, 1 to 64, empty is 8. It is how many devices one node backs up at the same time, in the scheduled run, in the hourly retry and in Back up now. It is saved like the other fields and is the same on every node.

### Changed
- The default is 8, up from a fixed 4.

### Verified
- Go tests: the value is limited and defaulted, and the settings API refuses 65. Not tried with a live run.

## [v49] - 2026-12-07 — Alert when a device cannot be backed up

### Added
- Alert **Device backup failed** (Configure ▸ Alerts, on by default, warning). One alert per device, named after it, while the last try of that device failed; it clears when a backup works. The default is two hours of failing (the node tries again every hour), and the usual up/down counting can be changed. It is raised by the node that owns the device, so a cluster does not raise it once per node. It links to Monitor ▸ Backups.

### Changed
- The older alert **Backup failed** is now called **Node backup failed**: it is about the node's own configuration backup (Configure ▸ Backup), not the devices.

### Verified
- Go test: a device that cannot be reached is reported bad with its error, one that works is not, and a device never tried is left out. Not tried with a live alert.

## [v48] - 2026-12-07 — Delete from the right-click menu

### Changed
- Settings ▸ Backups: the Remove button on every login and every device added by hand is gone. Right-click the row and choose **Delete**, as on the other pages. A login asks first, since devices that name it stop being backed up; a device is deleted at once, as Remove was. The row also takes the context-menu key.

### Verified
- In a live browser: right-click on a login row shows Delete, it asks, and the row goes; the Remove buttons are gone from both tables.

## [v47] - 2026-12-07 — Optional encryption at rest for the stored configurations

### Added
- **Encrypt the stored configurations** (Settings ▸ Backups ▸ Encryption). It needs a passphrase. Turning it on seals every stored version, and every new one, with a key made from the passphrase (the same AES-256-GCM seal as the logins); turning it off unseals them. The conversion can be interrupted and run again; both forms are read meanwhile (a sealed file is told by its header). `POST /api/backups/encrypt`.
- Open, Compare, file and zip downloads and the MCP tools show the text, as before; only the files on disk and in the synced folder are sealed. Versions list the length and hash of the text, so the same configuration is still not stored twice.
- A new passphrase seals the configurations again with the new key.
- The passphrase is kept and shown exactly as before, also while this is on, and can be changed on the same page (everything is sealed again).

### Limits
- The kept passphrase is sealed under the cluster secret, so whoever has the cluster secret and a copy of the synced folder can read the configurations; without the cluster secret a copy of the folder cannot. Each node keeps a key derived from the passphrase in its state directory (needed to back up unattended), so a copy of a running node's whole disk still opens the configurations; a copy of the synced folder alone does not.

### Verified
- Go tests: on, off, a new version while on, the same text not stored twice, a changed passphrase (still shown), a node without the key refused, an interrupted conversion finished.

## [v46] - 2026-12-06 — README: backups are plain text, only the logins are sealed

### Fixed
- The README (v45) said the stored configurations are sealed with AES-256-GCM and that a lost passphrase means unreadable backups. Both are wrong since v28: a backup on disk is the configuration as plain text, and the passphrase seals only the device logins (and is kept, sealed under the cluster secret, since v26). The Encryption paragraph and the Status table now say so, and that whoever can read the folder or the disk can read the configurations.

### Verified
- Against `internal/backup/store.go` (a version is written as it is) and the text of the settings page and its help, which already said so.

### Not verified
- No code changed. The README's description of the TLS and signing between nodes is filedir's and was not re-checked here.

## [v45] - 2026-12-06 — README and changelog cleaned up

### Changed
- The README describes a backup tool first, and the folder sync (the section "Replication") as the way the backups reach every node. "The Files page" is "the Backups page" throughout; the sections "What you get", Status, the MCP tools table (now with the backup tools), Security, Replication and Contents are current, and the text that repeated itself (the folder sync was described twice) is merged.
- QUICKSTART no longer tells you to add a `configs` folder (the default folder holds the backups), names Monitor ▸ Backups and Operate ▸ Scheduler, and calls the step about other folders optional.
- This changelog: a summary of where things are now, and the entries v38 to v44 shortened. v1 to v37 are unchanged, as the project rules ask; say if they should be condensed too.

### Verified
- The README's links to its own sections and to the pictures resolve. The MCP tool descriptions and the menu paths I rewrote (Operate ▸ Scheduler, Monitor ▸ Backups, the right-click menu) were compared with the code and with the live pages from v44. `TestVersionIsPlainInteger` passes.

### Not verified
- No code changed. The README sections about gateways, BGP, DNS registration and privacy were not rewritten and not re-checked.

## [v44] - 2026-12-06 — screenshots from ConfigDirector

### Changed
- The four pictures in `snaps/` were made by FileDirector. They are replaced by eight taken from a running cfgdir: the Backups page, its right-click menu, Diff, Properties, Monitor ▸ Files, Monitor ▸ Backups, and Settings ▸ Backups ▸ Devices and Logins. `files.png` and `files-menu.png` became `backups.png` and `backups-menu.png`, and the README refers to them.

### Fixed
- The Devices table in Settings ▸ Backups cut off the platform, address and login. The columns have a minimum width now.

### Verified
- On a live daemon (PAM sign-in, three fake FortiOS API servers, two versions of each firewall): the new tabs, the backups, Diff, Monitor and the hidden `_cfgdir`. No console errors in headless Chromium, dark theme.

### Not verified
- Light theme not photographed. The devices in the pictures are fake (127.0.0.1, different ports).

## [v43] - 2026-12-06 — `_cfgdir` is not listed

### Changed
- The Backups page and its search no longer show `configs/_cfgdir` (or `_cfgdir` when `configs` is a synced folder of its own). It is hidden from listings only: the sync still carries it and a path typed by hand works.

### Added
- `TestBackupInternalIsHidden`.

### Verified
- `gofmt`, `go vet`, `go build` and `go test -race ./...` pass.

### Not verified
- `List` itself has no test, only the helper that decides what is hidden (checked on a live daemon in v44).

## [v42] - 2026-12-06 — README and QUICKSTART no longer describe the removed files site

### Changed
- Removed from both: the end-user files site, WebDAV, Files-only groups, the public links and the MCP tools `files_download_url` and `files_upload_url` (all gone since v31 to v36). They say where backups are set up, and the MCP notes name the backup tools.

## [v41] - 2026-12-06 — Logins save themselves

### Changed
- Settings ▸ Backups ▸ Logins has no Save button: a login is written when you leave a field. A new login is written once it has a name and a user, password or key; an existing one on any change. The password and key boxes empty after a save.

### Verified
- Headless Chromium with a stubbed API: a name, user and password typed and left made one login post with all three.

## [v40] - 2026-12-06 — a tidier Logins form

### Changed
- The form sits under the list behind a divider; Name, User and Password are one row and the key or token has a full-width box. **Add a device** has room above it.

## [v39] - 2026-12-06 — Settings ▸ Backups in tabs

### Changed
- Three tabs, like the Settings page around it: **Encryption**, **Devices** and **Logins**. A passphrase change keeps you on the tab you are on.

## [v38] - 2026-12-06 — Backups work without indir

### Changed
- **Devices and logins can be added in the GUI.** The engine already backed up devices listed by hand, but nothing in the GUI could add one, so devices had to come from indir. Settings ▸ Backups has **Devices added here** (name, platform, address, port, login name, "No check") and **Logins** (name, user, password, SSH key or API token; a secret is never shown again and an empty box keeps what is stored). A device added is backed up within a minute. indir still works, alone or mixed with hand-added devices.
- The server refuses a hand-added device with a duplicate name, a name starting with `_`, or a port outside 1 to 65535. With no indir address set, indir is never contacted and no indir error is shown.

### Added
- `TestStandaloneWithoutIndir`, and a web test for the refusals.

### Verified
- `gofmt`, `go vet`, `go test -race ./...`, `CGO_ENABLED=0 go vet` and `go test`, cross-builds for linux/amd64, arm64, arm, 386 and riscv64, `node --check` on the GUI scripts. The new cards in headless Chromium against a stubbed API.

### Not verified
- Not run against a real device in this release (v44 ran against fake FortiOS servers). No auth, cluster or file-engine code changed, so the PAM and multi-node runs were not repeated.

## [v37] - 2026-12-06 — the Files page works again after v36

- v36 left one reference to the removed site setting in the file list's column heads, so the Files page stopped with "SITE is not defined". Removed it.

## [v36] - 2026-12-06 — the end-user files site's code is gone

- The code behind the removed end-user site is deleted: WebDAV, public download and upload links, the sign-in and session sharing meant for end users, `files.html`, and the MCP tools `files_download_url` and `files_upload_url`. The management GUI's Files page and Backups are unchanged.
- The copy-a-tree helpers that the Files page and MCP still use were kept and renamed (`TreeTarget`, `CopyTree`, `TreeSize`).
- The file tests that exercised the shared handlers (fetch from a URL, copy, move, duplicate, empty trash, size, resumable upload, read-only accounts, speed limits) now run against the management GUI. The tests of the removed site are gone.

## [v35] - 2026-12-05 — v34 reads a configuration that still has the Files-only groups

- v34 removed the settings but the configuration reader refuses keys it does not know, so a configuration that had `files_group` or `files_read_group` would not have loaded. It reads and drops them now.

## [v34] - 2026-12-05 — "Files-only groups" and "Files-only read-only" are gone

- **Configure ▸ Web GUI no longer has Files-only groups and Files-only read-only**: they were for the people who signed in to the end users' files site, which is not served any more (v31). Who may sign in is the Full-access groups and the Read-only groups. A configuration that still has `files_group` or `files_read_group` still loads (v34 as first built refused to start with them; v35 reads and drops them) and the two keys are not written the next time it is saved; the groups are no longer in what the cluster shares, nor in what is looked for in the directory. The help no longer speaks of the files site or WebDAV.

## [v33] - 2026-12-05 — the Backups browser works the same whichever node the Node menu has picked

- With another node picked in the Node menu, the file browser was read-only and showed that node's copy (and its trash). The folders are the same on every node, so it now ignores the Node menu: the page always works on the node you are signed in to, with the full menu (Upload, New, Rename, Delete, Backup, Diff). The trash is that node's. Only the speed test still goes to the node picked.

## [v32] - 2026-12-05 — how many backups to keep

- **Configure ▸ Settings ▸ Backups ▸ Devices ▸ Backups to keep**: the number of backups kept of each device (the newest). Empty keeps all, as before. The older ones are deleted when the next backup of the device is stored, not when the number is changed.

## [v31] - 2026-12-05 — no files site: the management GUI is the only interface

- **The gateway addresses (the VIPs, port `settings.mcp_port`) answer `/mcp` and nothing else.** The sign-in page and the Files/Backups pages that people could reach there are gone, and so is what that site served: the WebDAV share (`/dav`), the public download and upload links (`/dl`, `/up`) and the end users' sign-in. Everything is in the management GUI (Files, Monitor ▸ Backups), on the node's own address.
- Not removed yet: the code of the files site and its settings (the files groups under Configure) are still in the program, unused. Say if they are to go.

## [v30] - 2026-12-05 — Diff and reading do not depend on the folder's name

- The file browser recognises a backup by its file name (`2026-12-05-163857.cfg`, or an older `1796511217-0b6114ea1bcc.cfg`) under a device's folder, wherever the folder is: Diff in the menu of two or more selected, and the readable text on opening, no longer need the folder to be called `configs`.

## [v29] - 2026-12-05 — backups are named for their date and time, and open for reading

- **A backup is named `2026-12-05-163857.cfg`**: the date and time (of the node's clock) it was first seen. Backups from earlier releases (named by seconds and a hash) are renamed, and written as plain text, the first time a node that can read them runs. Two in the same second, or a clock that went back, are put a second after the one before. The hash is no longer in the name; the pages still show it.
- **Double-click on a backup shows it** (read-only, without Save): a configuration with a stray byte in it is no longer taken for a binary file and downloaded, and one up to 16 MB opens (other files: 1 MB as before).
- The Diff of two or more selected backups names them by their date and time.

## [v28] - 2026-12-05 — the configurations are stored as plain text

- **A backup on disk is the configuration itself**: `configs/<device>/<time>-<hash>.cfg` is the text the device gave, so it can be read anywhere and copied back to the device. Only the logins (and the passphrase file) are sealed. Versions that an earlier release sealed are written as plain text the first time a node that can open them runs (or when the passphrase is changed); a file that cannot be opened is left as it is.
- The passphrase now seals the device logins only; its texts say so. "Download as zip" gives the real configurations too.

## [v27] - 2026-12-05 — the configurations can be read, and compared from the file browser

- **A backup opens as text.** In the Backups tree, opening a file under `configs/<device>/` (or downloading it) gives the configuration itself, not the sealed file on disk. "Download as zip" of a folder still gives the sealed files.
- **Diff.** Select two to twelve configurations (Ctrl or Shift click), of one device or of several, and right-click ▸ **Diff**. They are compared two by two, by device and oldest first, with the same options as Monitor ▸ Backups (hide time stamps and counters, lines of context, unified or side by side). New call: `POST /api/backups/diffs`.

## [v26] - 2026-12-05 — the passphrase can be read

- The passphrase is kept, sealed under the cluster secret, in `configs/_cfgdir/pass.enc`, and Configure ▸ Settings ▸ Backups shows it in its box (behind the eye) every time, also after a reload. Edit the box to change it. A passphrase set before this version is kept the next time a node is given it. It is only as secret as the cluster secret: whoever has that and the folder can read it. If it was changed on another node, the old one is not shown.

## [v25] - 2026-12-05 — the passphrase stays in its box, and every box has the eye

- Configure ▸ Settings ▸ Backups: a passphrase set on the page stays in the box (one box, "Passphrase"; the eye shows it; edit it to change it) for as long as the page is open, instead of being emptied. The server still keeps it nowhere, so after a reload the three boxes (Current, New, Again) are back.
- The "Current passphrase" box has the eye too (it was left out as if it were the sign-in box).

## [v24] - 2026-12-05 — v23 with the passphrase test brought up to date

- No change in behavior: the web test that expected a short passphrase to be refused now checks that an empty one is.

## [v23] - 2026-12-05 — "Backup" in the folder menu of the Backups tree

- Right-click on `configs` or on a device's folder in the tree: **Backup** backs up every device, or that one, now (the same as "Back up now" on Monitor ▸ Backups). A failure is shown in a dialog; the tree reloads when it is done. It is not there on a read-only site or on `_cfgdir`.

## [v22] - 2026-12-05 — no Save buttons on the backup settings; the schedule is a scheduled task

- **Configure ▸ Settings ▸ Backups has no Set or Save button any more.** The passphrase is set when it has been typed twice (to change one, with the current one too), and "Never back up" is written when you leave it.
- **A passphrase can be one character or longer** (it was 12). An empty one, or one that starts or ends with a space, is still refused.
- **The schedule is a task of Operate ▸ Scheduler, "Back up the devices"** (action `backup_devices`), every night between 02:00 and 03:00 UTC, each node at a time of its own, doing the devices it pulls. A configuration gets the task once; one that is deleted stays deleted. "Every (hours)" is gone from the Backups settings: change the times of the task, or add more tasks. The result of each run is in the task's history. A device that is new (indir has just sent it) is still backed up at once, and one that failed is tried again after an hour.

## [v21] - 2026-12-05 — the devices' directories are under configs

- **The backups are in the `configs` directory of the root folder**: `/configs/<device>/<version>.cfg`, with the control files in `/configs/_cfgdir`. The tree of the Backups page shows `configs` and nothing else beside it (v18 to v20 had put the devices and `_cfgdir` straight under `/`).
- The directories those releases made in `/` (a device's, and `_cfgdir`) are moved into `configs` the first time a node starts. Only directories that hold a version or a status are moved, and nothing is moved over something that is already there.

## [v20] - 2026-12-05 — Monitor ▸ Files: the ring no longer sweeps again at every refresh

- The ring and the tiles at the top of Monitor ▸ Files were drawn again at every refresh (every 5 seconds), so the ring emptied and filled again each time. They are now drawn again only when a number in them changed.

## [v19] - 2026-12-05 — the devices come from indir, with nothing to set up here

- **Add this ConfigDirector to indir and tag devices `backup` there: that is all.** indir (v191) sends the devices and the logins they use (the new MCP tool `backup_sync`, which needs a read-write key), and they are backed up on the schedule. The list replaces the one sent before; the logins are kept sealed with the backups under their names. A device whose platform has no backup, or with a name that is not a folder name, is left out and indir is told which.
- **Configure ▸ Settings ▸ Backups has two cards**: Encryption and Schedule. The indir address, the MCP key for indir, the tag, the logins and the devices to add by hand are gone from the page (asking indir for them from here still works if an installation had it set).
- The empty Backups page says "No devices yet." until indir has sent them.

## [v18] - 2026-12-05 — Backups is the file browser again, laid out by device

- **The first entry of the menu, "Backups", is the file browser** (it was, until v9). Its tree is the root folder `/`, with one directory for each device and one file for each version in it (`<unix time>-<hash>.cfg`, sealed), and nothing else in the way.
- **The backups are kept straight in the root folder** now, no longer in `devices/` inside a `configs` directory of it: `/<device>/<version>.cfg`. The control files (`_cfgdir/`: settings, logins, key) stay in the folder, and a name that starts with `.` or `_` is not a device. A backup folder that an earlier release made (a synced folder named `configs`, with `devices/` in it) is not read any more; nothing was moved. There were no releases that had kept real backups in it.
- **The page with the devices, the versions and the compare is Monitor ▸ Backups** (as in v8). The file browser is gone from Operate.

## [v17] - 2026-12-05 — the backup settings are under Configure ▸ Settings ▸ Backups

- **The backup settings moved from the dialog on the Backups page to Configure ▸ Settings ▸ Backups**, and are four cards instead of one long dialog: **Encryption** (the passphrase), **Devices and schedule** (indir, tag, hours, devices left out), **Logins** (a table, with Change and Remove) and **Other devices** (those indir does not list, in a table). The gear on the Backups page is gone; that page has only **Back up all now**.
- A read-only account sees the settings but cannot change them. The help "?" has a page for the tab.

## [v16] - 2026-12-05 — every page is 1500 px wide

- The pages, the top bar and the notices above them are all at most 1500 px wide (they were 1150, and wider for a few pages), the width the Dashboard and Devices have in InsightDirector.

## [v15] - 2026-12-05 — the "?" is in the top bar

- The help "?" no longer floats over the top right corner of the page (where it sat on the first card's header). It is the last item of the top bar, in the same row as the Node picker, which is there on every page; with one node the bar holds the "?" alone.

## [v14] - 2026-12-05 — "No devices yet."

- The empty Backups page says just "No devices yet."

## [v13] - 2026-12-05 — no second settings button

- The empty Backups page no longer has an **Open settings** button next to the gear; it says to use the gear.

## [v12] - 2026-12-05 — a cleaner Backups header

- The header of the Backups page is one row: the title, the filter, **Back up all now** and a **gear** for the settings (they had wrapped onto two rows with a full-width Settings button).
- With no device yet, the page says so in the middle with one button, **Open settings**.

## [v11] - 2026-12-05 — the Backups page no longer stays on "Loading…"

- With no device added yet, the server answered the page's first call with `"devices": null` and the page stopped on an error it did not show, so it said "Loading…" for ever. The server now sends an empty list and the page copes with a missing one; it says "No devices yet. Open Settings to point at indir, or add a device by hand." The files site's Backups tab had the same fault.
- A test calls the management GUI's `/api/backups/overview` with the default root folder.

## [v10] - 2026-12-05 — the file browser's card says "Backups"

- The card of the file browser (Operate ▸ Files) is titled "Backups" in the management GUI, as the folders in it hold the backups. The files site keeps "Files".

## [v9] - 2026-12-05 — Backups is the first entry of the menu

- **The first entry of the menu is "Backups" and opens the backups page**, which is also the page a signed-in browser lands on. Monitor ▸ Backups (v8) is gone as it would be the same page twice.
- **The file browser is Operate ▸ Files.** Monitor ▸ Files (the folders' sync status) is unchanged. A bookmark to `#files` still opens the file browser.

## [v8] - 2026-12-05 — Monitor ▸ Backups

- **The backups page is on the management GUI's Monitor menu, first in the list.** It is the page the files site has as its Backups tab (devices, their versions, compare, back up now, the settings and the passphrase), served to the management GUI's own sessions; a read-only account can look but not change, as everywhere. Every node keeps the same backups, so the node picked in the top bar makes no difference to it.
- The top entry of the menu is "Files" again (the file browser); v7 had renamed it to "Backups".

## [v7] - 2026-12-05 — a default folder, and "Files" is "Backups"

- **A new installation has one folder, named `/`, kept at `/var/lib/cfgdir/folders/root`** (made if missing). It is there when the configuration has no `files` setting at all; deleting the last folder leaves the setting empty and it does not come back.
- **The backups are kept in the `configs` directory of that root folder.** An installation that already has a synced folder named `configs` keeps using it, so nothing moves.
- **The top entry of the menu, and the title of its page, say "Backups"** instead of "Files" (the files site keeps its two tabs, Files and Backups). Monitor ▸ Files, which is about the folders' sync, keeps its name.
- Needs a restart to take effect on an existing installation, and only gives the folder to one that has no `files` setting yet: one that already has folders is left as it is. One without folders gets `/` the next time its configuration is read.

## [v6] - 2026-12-05 — Monitor ▸ Files no longer shows the word "null"

- With no folder set up, the top of Monitor ▸ Files showed the text "null" above the Files card. The page now draws nothing there until a folder exists.

## [v5] - 2026-12-05 — Backups of PAN-OS and BIG-IP

- **PAN-OS firewalls are backed up** through the XML API: the running configuration, as Export named configuration snapshot saves it, over HTTPS (port 443, or the device's port). The login's token is the API key and is sent in the `X-PAN-KEY` header, never in a URL. With no token but a user name and a password, a key is asked for at each run (a POST: the password is in the body, never in a URL) and used for that run only. An error answer (`<response status="error">`) or a login page is refused, never stored as a configuration.
- **BIG-IP is backed up** over SSH with `tmsh -q show running-config` (the whole configuration in tmsh's text). A login whose shell is tmsh does not know the word `tmsh`, so when the first form is refused the command alone is tried. Both only read.
- The masking for MCP knows the secrets of both: PAN-OS's `phash`, `password`, `key`, `pre-shared-key` and the like (the text of the element is hidden, the tag stays) and BIG-IP's `encrypted-password` and `passphrase`.
- indir's platform ids `panos` and `bigip` are now picked up by the `backup` tag, and the Backups page lists them.
- Tested against a fake PAN-OS API and a fake SSH; not tried on a real firewall or BIG-IP. Not read: Panorama (its own configuration and the templates it pushes), and BIG-IP's UCS archive (certificates and keys files; `tmsh show running-config` has the objects, not the files they point to).

## [v4] - 2026-12-04 — upgrades no longer need a reboot when the Go toolchain gets killed

- A node could fail an update with "go build failed: signal: terminated" a few seconds into the build (seen with the snap-packaged Go) and keep failing until rebooted. The updater now retries the build up to 3 times when the toolchain dies from a signal; real compile errors and the timeout still fail at once.
- The build runs in its own process group, and a non-snap Go is preferred over /snap/bin/go. The failure message names the Go binary used.

## [v3] - 2026-12-02 — Topology: Paste anycast on a gateway

Right-click an anycast address ▸ Copy ▸ Anycast address / All anycast addresses, then right-click another gateway ▸ *Paste* ▸ the same two choices. The paste was written but the gateway's menu did not list it.

## [v2] - 2026-12-02 — The dashboard look on every page (as in indir v57)

### Changed
- The page kit and styles of indir (`webui/app/kit.js`, the Dashboard CSS: cards with an accent line, tiles, the ring) are in cfgdir. Cards, `.stat` and `.qtile` are restyled everywhere, so the Configure forms, Monitor ▸ Node and MCP usage pick them up.
- Hero ring and/or tiles on: Monitor ▸ Files (folders in step, nodes, files, conflicts, problems), Alerts, Gateways, Cluster (Monitor and Operate), Anycast (Monitor and Operate), Log, Capture, Operate ▸ Node, Scheduler, History, Upgrade, Users and Certificate.
- The rings are built with their final value and sweep in with a CSS animation made only when the ring is made, so a poll no longer empties and redraws them (indir v61).
- The topology map has indir's finished look (backdrop, glow by status, rounded squares, pill legend), with the same layout.

### Verified
- `node --check` on every script, `gofmt`, `go vet`, `go test .` (CGO_ENABLED=0), and headless-Chrome screenshots of Cluster, Gateways, Scheduler, History, Upgrade and Monitor ▸ Files.

### Not verified
- The Topology map, Backups, Files and the other ported pages in a browser; a real cfgdir.
- indir-only parts were not ported: the recheck menu entry and the combined search and filter box (cfgdir has no device poller or global search).

## [v1] - 2026-12-01 — ConfigDirector: forked from filedir, with network configuration backup

Forked from filedir v126. Names were changed from filedir to cfgdir, so a cfgdir node shares no state directory, service, cookie or update channel with a filedir one.

### Added
- **Backups** (`internal/backup`, the Backups page of the files site, `/api/backups/*`). Devices come from indir (`nms_inventory`, devices tagged `backup`, or all with a collector) and from a list kept here; each is pulled by one node (rendezvous hashing over the nodes that are up) and a version is stored, unfiltered and sealed (AES-256-GCM), only when the text differs from the newest.
- Collectors: SSH (`show running-config`; Junos `show configuration`) for iosxe, ios, nxos, eos, aoscx, junos, and the FortiOS full backup API (scope global). A login is kept under the name indir shows for the device.
- The Backups page: devices, versions, compare two to twelve versions (unified or side by side, context lines, time stamps and counters hidden or shown), view and download a version, run now, settings and logins.
- **A passphrase you control** (Backups ▸ Settings ▸ Encryption). The key for the sealed backups and logins comes from it (PBKDF2-SHA256, 600,000 rounds); the folder holds a salt and a check value only. Setting or changing it seals everything again (the new key file is written first, the old key stays a fallback, so an interrupted change loses nothing). Each node is given it once and keeps the derived key in its own state directory; a node without it is locked and the Backups page asks for it. Without a passphrase the key still comes from the cluster secret.
- MCP tools `backup_devices`, `backup_versions`, `backup_get`, `backup_diff` (secrets hidden, except for a key or source at privacy level `none`: none means none), `backup_run` (read-write keys).

### Changed
- Product, binary, service, state directory, config file and cookie names: filedir → cfgdir.
- Ports are 11111 (GUI), 11112 (cluster) and 11113 (file transfer); gateway ids start at 58.

### Verified
- `gofmt`, `go vet ./...` and `go test ./...` with CGO_ENABLED=0: the new tests (diff against a rebuild from the script, sealing, change-only storage, a failed pull never replacing a version, ownership stability, indir inventory parsing, the web API end to end, secrets masked in MCP, the passphrase set, unlock, change and an interrupted re-seal) pass.
### Not verified
- Against a real device: no SSH or FortiOS call was made from here (the tests use a fake collector). The page was not opened in a browser here. `go build` with cgo (PAM headers are not installable in the build sandbox), the cross-compiles and `go test -race` were not run. `TestUpdateBuildApplyAndRollbackGuard` fails here only because it builds with cgo.
