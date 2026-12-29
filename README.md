# ConfigDirector

**ConfigDirector backs up the configuration of every switch and firewall, keeps every version unfiltered, shows what changed between any versions, and keeps a copy on every node.**

It runs on one or more Linux machines (nodes). Each device is pulled by one node over SSH or the device's API, every changed configuration is stored as a new version, and the versions spread to the other nodes by a built-in folder sync, so losing a node loses nothing. You look at the backups, compare versions and set everything up in a web GUI, and an AI assistant can read them through an MCP server. It started as a fork of filedir and keeps its cluster, gateway (shared virtual IP, VIP), web GUI, MCP server and update machinery.

![The Backups page: the versions of one device](snaps/backups.png)

The pictures in this README come from the GUI running against made-up data, so the names and numbers in them are examples.

## Contents

- [Features](#features)
- [What you get](#what-you-get)
- [Status](#status)
- [Ports](#ports)
- [How it works](#how-it-works)
- [Install, upgrade, uninstall](#install-upgrade-uninstall)
- [Connecting an assistant](#connecting-an-assistant)
- [MCP tools](#mcp-tools)
- [Security](#security)
- [MCP usage](#mcp-usage)
- [Privacy levels](#privacy-levels)
- [Clustering](#clustering)
- [Anycast addresses, BGP and OSPF](#anycast-addresses-bgp-and-ospf)
- [Neighbor discovery (LLDP)](#neighbor-discovery-lldp)
- [Replication](#replication)
- [DNS registration](#dns-registration)
- [Configuration file](#configuration-file)
- [Build from source](#build-from-source)
- [License](#license)

## Features

### Backups

- **Collectors** for Cisco IOS, IOS-XE and NX-OS, Arista EOS, ArubaOS-CX, Juniper Junos, Fortinet FortiOS (every VDOM), Palo Alto PAN-OS, F5 BIG-IP, Infoblox NIOS and Technitium DNS Server. See [What you get](#what-you-get).
- **Every version kept whole**: the configuration is stored unfiltered, and only when it changed.
- **Restorable archives** of Infoblox and Technitium, besides a readable record that can be compared.
- **Scheduled** daily unless you change it, or on demand from the right-click menu, an assistant or InsightDirector.
- **Retention**: how many versions of each device to keep.
- **Devices by hand or from InsightDirector**: tag a device `backup` there and it is backed up here.
- **Logins** by user and password, SSH key or API key, with an enable password where needed. They are always sealed with AES-256-GCM.
- **Encryption at rest** for the configurations too, if you switch it on.

### Reading and comparing

- **Backups page**: a tree of the devices and their versions, with everything in the right-click menu.
- **Diff** of two to twelve versions, side by side or unified, with or without time stamps and counters.
- **Download** one version, a folder or a selection as a zip.

### On every node

- **A full copy everywhere**: the versions spread to all nodes by a built-in folder sync. See [Replication](#replication).
- **Each device pulled by one node**; when that node goes away, another takes over.
- **Monitor ▸ Files** shows how each node stands with the others.

### Alerts

- **Device backup failed**, **device backup overdue** and **device list not updating**, so a backup that quietly stopped is noticed.
- **State of the nodes**: gateways, certificates, node backups, CPU, memory and disk.
- **Webhook**, acknowledge, silence, and repeats while an alert is open.

### High availability

- **One shared address** (IPv4, IPv6 or both) served by every node, so the console and the assistants keep the same address when a node fails or restarts. See [How it works](#how-it-works).
- **Load spread over the nodes**, with virtual MAC addresses or the nodes' own. Nodes find each other by multicast or a unicast list.
- **Anycast addresses** announced over BGP (with BFD) or OSPF, and withdrawn by a node that cannot answer. See [Anycast addresses, BGP and OSPF](#anycast-addresses-bgp-and-ospf).
- **Pause a node** for maintenance; the others take over first.

### Running the cluster

- **Managed from any node**: shared settings and certificates are copied to all of them. See [Clustering](#clustering).
- **Automatic failover** of the primary role with three or more members.
- **Updates one node at a time**, uploaded or fetched from GitHub. The first node has to run well before the rest follow, and a failed update is rolled back.
- **Configuration history**: every change is saved, and can be compared, restored and downloaded.
- **Scheduler** for backups, pauses, restarts, updates and commands of your own.
- **Backups of the nodes** over SFTP, to your servers or to each other.
- **DNS registration** of the nodes and gateways by signed dynamic updates. See [DNS registration](#dns-registration).

### Managing it

- **Web GUI** on every node and on the shared addresses, where one sign-in holds on all nodes, in light, dark or automatic colours, with help for every page and field.
- **Command line** for the same jobs.
- **Sign-in** with system accounts, LDAP or Active Directory, Google, Microsoft or any OpenID Connect provider, with read-only accounts and a lockout after failed attempts.
- **Certificates**: install your own, create a request, or start with the self-signed one.
- **Node charts, packet capture and log**: on one node or the whole cluster. Captures open in Wireshark.
- **Network tools** in the right-click menus: ping, traceroute, lookup, scan and whois.
- **Monitoring by others**: Prometheus metrics, SNMP, syslog forwarding and LLDP.
- **Troubleshooting bundle** in one download.

### AI assistants (MCP)

- **List, read and compare backups** over [MCP](https://modelcontextprotocol.io), and start one with read-write access. See [MCP tools](#mcp-tools).
- **Access by address or key**, with an expiry date if you like.
- **Privacy levels** hide addresses, AS numbers, serial numbers and words of your own from an assistant. See [Privacy levels](#privacy-levels).
- **Usage**: who asked what, how often and how much. See [MCP usage](#mcp-usage).

## What you get

**Devices.** Add them by hand under Configure ▸ Settings ▸ Backups, or let indir send them. Both work, alone or together. A device of indir that carries the tag `backup` (the tag is configurable, or back up everything that has a collector) is backed up automatically, and a device you tag later is picked up within ten minutes.

**Infoblox.** NIOS has no configuration text, so two things are taken through the WAPI of the grid master. Every run (daily) reads the grid's objects (members, zones, networks, ranges, fixed addresses, DHCP options, admin groups and the DNS records) and stores them as a readable list, one JSON object per line and sorted, so Compare shows what changed; it is a record, not something to restore from, and a setting leaves the DNS records out if the grid is large. Weekly by default (Settings ▸ Backups ▸ Devices) the grid's own database archive (`getgriddata`, type BACKUP) is streamed to disk, the newest four kept; that is the one to restore from, also taken by **Backup** (in the background, not when set to never), downloaded from the device's page and sealed in chunks if encryption at rest is on. Use a user and a password as the login, with read access to the objects and permission to back up the grid. The archive is large: it is copied to every node by the file sync, so leave disk for it. Not yet tried against a real grid: it was written from Infoblox's WAPI documentation and tested against a simulated one.

**Technitium DNS Server.** The same two parts, through its HTTP API. Every run (daily) stores a readable record: the settings (sorted, indented JSON), every zone as a standard zone file, the block and allow lists, the DHCP scopes and the installed apps, so Compare shows what changed. It is not made to restore from. Weekly by default the server's own backup zip (Settings: authentication, DNS, web service, log settings, zones, the lists, scopes and apps, but not the statistics, the query logs or the downloaded block list files) is streamed to disk, sealed in chunks if encryption at rest is on, the newest four kept; that is the one for the server's Restore. **Backup** takes it too, in the background (not when set to never). The login is an API token (create one under Administration ▸ Sessions; it does not expire) or a user name and a password, with which a session is opened for the run and closed again; two-factor needs a token. Requests are POSTs with the parameters in the body, never in a URL. The port decides the scheme: 5380, the server's default, is plain HTTP (the token and the backup travel in clear, so use it on a trusted network only), any other port, and none (53443), is HTTPS. The account needs View on the settings, zones, lists and DHCP, and the backup permission (Settings: Delete) for the archive. Not yet tried against a real server: written from Technitium's API documentation and tested against a simulated one.

**Collectors.** cfgdir has its own: SSH `show running-config` for IOS-XE, IOS, NX-OS, EOS and AOS-CX, `show configuration` for Junos, the full-backup API of FortiOS (every VDOM, as System ▸ Configuration ▸ Backup saves it), the XML API of PAN-OS (the running configuration, as Export named configuration snapshot saves it; the login's token is the API key, or give a user and a password and a key is asked for at each run) `tmsh show running-config` over SSH for BIG-IP, the WAPI of an Infoblox grid master and the HTTP API of Technitium DNS Server (see below). The OpenSSH client (`ssh`) must be installed on the nodes. The first connection to a device learns its host key; a device marked insecure (in indir, or **No check** here) is not checked.

**Logins.** A device names the login it uses; the login (user and password, SSH key, or FortiOS API key) is kept here under that name, sealed. indir sends only the name of a login, never its secret, so the logins are made here either way. Settings ▸ Backups has three tabs, **Encryption**, **Devices** and **Logins**, and nothing on them has a Save button: a field is written when you leave it. An IOS, IOS XE or EOS login that starts at the `>` prompt can also hold an **enable password**: the backup then enables in an interactive session before it reads the configuration.

![Settings, Backups, Devices](snaps/settings-devices.png)

![Settings, Backups, Logins](snaps/settings-logins.png)

**What is kept.** The whole text, unfiltered, whenever it differs from the newest version (the version is named for its date and time; a run that finds no change writes nothing). Files are written once and never changed. *Backups to keep* limits how many are kept of each device (the newest), *Never back up* leaves devices out by name, and *Devices at once* (default 8, at most 64) is how many a node backs up at the same time. A device is backed up by the scheduled task (daily at 02:00 by default, Operate ▸ Scheduler), by right-click ▸ **Backup** (or **Back up all now**) on Monitor ▸ Backups, or by `backup_run`.

**Encryption.** By default the stored configurations are plain text, so they can be read anywhere and copied back to a device; anyone who can read the folder, or a copy of a node's disk, can read them, secrets included. What is always sealed (AES-256-GCM) is the device **logins**. Turn on **Encrypt the stored configurations** (Settings ▸ Backups ▸ Encryption; it needs a passphrase) and the configurations are sealed too, on disk and in the synced folder, under a key made from the passphrase. Open, Compare, downloads and the MCP tools still show them as text to signed-in users. Turning it off unseals them again. Limits: whoever has the cluster secret and the synced folder can read the kept passphrase and so the configurations; each node keeps a key derived from the passphrase in its state directory so that it can back up unattended, so a copy of a running node's whole disk still opens them, while a copy of the synced folder alone, or of another replica, does not. With a **passphrase** set (Settings ▸ Backups ▸ Encryption) the key comes from it (PBKDF2-SHA256, 600,000 rounds); without one it comes from the cluster secret. The server keeps the passphrase, sealed under the cluster secret, so the page shows it again behind the eye and you can change it there, and the other nodes of the cluster unlock themselves with that copy. Between nodes everything travels over TLS (see [Replication](#replication)).

**The Backups page.** The first entry of the menu. The folder tree is on the left and the list on the right: `configs` holds a folder per device, and a device's folder holds its versions, newest last. There are no buttons: everything is in the right-click menu. Click selects, Ctrl+click and Shift+click select several, and the menu then acts on the whole selection. Open reads a version as text. Select two to twelve versions and **Diff** shows what changed between neighbours, unified or side by side, with or without time stamps and counters (the storage always keeps them; only the view hides them). Right-click `configs` or a device and choose **Backup** to back it up now. You can also download a folder or a selection as a zip, and rename, copy, delete or upload files.

![The right-click menu on two selected versions](snaps/backups-menu.png)

![Diff of two versions](snaps/backups-diff.png)

Properties gives a file and a folder the same facts. For a folder, the size is everything underneath it.

![Properties of a folder](snaps/properties.png)

**Monitoring.** Monitor ▸ Backups lists the devices with how many versions each has and when each was last backed up, and has a button for each device and for all of them. A device whose last backup failed raises the alert **Device backup failed** (Configure ▸ Alerts) after two hours of trying. **Device backup overdue** opens when devices have had no good backup for 48 hours, whatever the reason (one alert per node, which names them), and **Device list not updating** when InsightDirector has not given its list for two hours.

![Monitor, Backups](snaps/monitor-backups.png)

Monitor ▸ Files lists every synced folder on every node, how each node stands with each other node, and which large files are being copied right now.

![Monitor, Files](snaps/monitor-files.png)

**On every node.** The versions live in the synced folder, and each node holds a full copy (see [Replication](#replication)). Each device is pulled by exactly one node, chosen by rendezvous hashing over the nodes that are up, so two nodes never write the same file; when a node goes down its devices move to the others. You can manage the whole cluster from any node, in the GUI or on the command line.

**MCP.** An assistant can read the backups (`backup_devices`, `backup_versions`, `backup_get`, `backup_diff`) and, with a read-write key, start a run. See [MCP tools](#mcp-tools).

**Who can read.** Everyone who may sign in to the web GUI sees configurations whole, secrets included, and read-only accounts may read but not change anything. Give GUI access only to people who may see the network's secrets.

**Set up.** Nothing to prepare for the storage: the backups are kept in the folder `configs` of the default synced folder `/` (at `/var/lib/cfgdir/folders/root`), or in a synced folder whose id is `configs` if you made one. Then open Settings ▸ Backups and add the logins and the devices, or point it at indir. `QUICKSTART.md` goes through it.

## Status

| Area | State |
|---|---|
| Backups | collectors for IOS-XE, IOS, NX-OS, EOS, AOS-CX, Junos, FortiOS, PAN-OS, BIG-IP, Infoblox and Technitium (a readable record, and the platform's own backup archive); versions kept unfiltered (plain text, or sealed if you turn on encryption at rest), logins sealed; Diff; devices by hand or from indir; passphrase |
| Replication | the folder sync: version vectors, block hashes, swarm fetch (partly downloaded files are shared too), conflict copies, trash, tombstones |
| Backups page | tree, multi-select, drag-and-drop upload, zip download, Diff, rename, copy, delete, properties |
| MCP | `backup_devices`, `backup_versions`, `backup_get`, `backup_diff`, `backup_run`, `backup_sync`, the `files_*` tools, `list_nodes`, `get_topology` |
| Web GUI | Backups (the default page), Topology, Operate, Monitor (including Backups and Files), Configure (including Folders and Settings ▸ Backups) |
| Also built in | VIP election, anycast, BGP, OSPF, LLDP, cluster, users, scheduler, updates, DNS registration |
| Not yet | rarest-first block ordering (blocks are taken in random order while a file is shared) |

## Ports

| Port | Use |
|---|---|
| 11111 | web GUI |
| 11112 | cluster (join, config, updates) |
| 11113 | file transfer between nodes (`cluster.file_listen`) |
| 443 | MCP and the GUI, on the gateway addresses |

Gateway ids start at 58.

## How it works

A **gateway** is one shared address, its VIP (IPv4, IPv6 or both), served by several nodes. The nodes of a gateway find each other over multicast, or over a unicast list where multicast is blocked, and elect one **controller (AGC)**. The rest are **forwarders (AFN)**. The controller answers ARP and IPv6 neighbor solicitations for the VIP with the MAC address of a node chosen by the gateway's load-balancing method, which is how clients get spread over all the nodes. That MAC is either a virtual one per node, which another node takes over if the node fails, or the node's own. The own-MAC mode, called real-MAC mode, is the default for a new gateway.

Every node that is active or forwarding answers on the VIP, and on the gateway's other addresses, with a listener of its own on port 443 by default (`settings.mcp_port`). It serves the MCP endpoint, `/mcp`, and the GUI as well, so the console is at `https://VIP/` on whichever node answers, and a sign-in holds on every node of the cluster. To keep those addresses to `/mcp` only, set `web.gateway_gui` to `false` (Configure ▸ Web GUI). The GUI also stays on port 11111 of the node's own addresses. If a node's MCP listener stops serving, the node withdraws its anycast addresses so traffic goes to a node that can answer.

An answer to an assistant is at most 1 MB by default and gets cut, with a note, beyond that. `settings.mcp_max_result_mb` (Configure ▸ MCP ▸ Largest answer) raises it to 8 at most. The assistant reads the answer into its context, and 1 MB of text is roughly 250,000 tokens, so ask for less before you raise it.

## Install, upgrade, uninstall

Ubuntu, Debian, Fedora, RHEL, Rocky, Alma, Arch and Manjaro work, along with their derivatives. cfgdir is Linux-only, because it uses macvlan, AF_PACKET and inotify.

```
tar xzf cfgdir_vN.tgz && cd cfgdir      # N is the release you downloaded
sudo ./install.sh [--add-user NAME] [--no-start] [-y] [--dry-run]
sudo cfgdir-uninstall [--purge]
```

The installer builds cfgdir from the source tree with Go 1.24 or newer, and fetches a toolchain if your distribution's is too old. It installs only the prerequisites you're missing: gcc and the PAM headers, iproute2, FRR, nmap, ping and mtr, snmpd and lldpd. Then it sets up the `cfgdir` group, the PAM service, the systemd unit and `/var/lib/cfgdir`. Run it again on a newer tree to upgrade; if the new version fails to start, it rolls back to the old binary.

`QUICKSTART.md` takes you through a first gateway and connecting an assistant.

## Connecting an assistant

1. **Let the caller in.**
   - By address: add it to `settings.mcp_acl`, for example `"10.0.0.0/24"`. A privacy level can follow it, as in `"10.0.0.0/24 strict"` (see [Privacy levels](#privacy-levels)). An entry can end with a note after a `#` (`"10.0.0.20 # mike's laptop"`, one line, up to 200 characters). The note says what the entry is for and changes nothing.
   - Or with a key that works from any address. In the GUI: Configure ▸ MCP ▸ Keys, right-click, **Add key**. It shows the key once. In the file, `{"name": "laptop", "key": "<at least 32 random characters>"}` in `settings.mcp_keys` does the same. Only a SHA-256 hash of the key is kept.
   - You can switch an entry or a key off without deleting it: right-click ▸ **Disable**. In the file, an address then ends with `disabled` and a key gets `"disabled": true`. It lets nobody in until you enable it again.
   - Keys and address entries can both expire, in UTC: `"expires": <unix time>` on a key, `10.1.1.50 until=2026-12-31T17:00Z` on an address. After that time the key is refused as expired and the entry allows nothing. The row stays in the list.
2. **Give the gateway a certificate the client trusts.** The GUI starts with a self-signed one. Install yours with `cfgdir --tls-install --cert-file F --key-file F`. The primary's certificate is copied to every node.
3. **Point the client at the VIP.** For Claude Code:

```
claude mcp add --transport http cfgdir https://GATEWAY/mcp --header "Authorization: Bearer KEY"
```

The endpoint speaks MCP over streamable HTTP with JSON answers (protocol versions 2024-11-05 to 2025-11-25). Requests from a browser page on another origin are refused.

## MCP tools

| Tool | What it does |
|---|---|
| `backup_devices` | the devices that are backed up: platform, address, number of versions, when it last changed, the result of the last run and the node that pulls it |
| `backup_versions` | the stored versions of one device, oldest first; each is a change |
| `backup_get` | one stored configuration, by version id, `latest` or `previous`, in parts if it is large (secrets shown as `<hidden>`, except at privacy level `none`) |
| `backup_diff` | the changed lines between two versions of a device, by default the one before the newest against the newest; time stamps and counters left out unless asked |
| `backup_run` | back up some or all devices now (read-write keys only) |
| `backup_sync` | set the devices to back up and their login names: what indir calls (read-write keys only) |
| `files_status` | each folder on every node: state, files, bytes, what is queued, peers and errors |
| `files_list` | the files and folders in a folder path, with size, time and version |
| `files_read` | download a file (text, or base64 in parts of up to 512 KB) |
| `files_write` | upload a file (read-write keys only; one call up to about 700 KB, larger files in parts) |
| `files_mkdir` | make a folder inside a synced folder (read-write keys only) |
| `files_copy` | copy a file or a folder tree, inside a folder or into another one (read-write keys only) |
| `files_move` | move or rename a file or folder tree, inside a folder or into another one (read-write keys only) |
| `files_delete` | delete a file or folder tree; it goes to the folder's trash for 30 days (read-write keys only) |
| `files_trash`, `files_trash_restore`, `files_trash_empty` | look at the trash of the node that answers (each node keeps its own), put something back, or remove it all for good (restore and empty: read-write keys only; empty needs `confirm: true`) |
| `list_nodes`, `get_topology` | the cluster: the nodes (reachable, paused, primary, version, update state) and the gateways with their active node and anycast addresses |

An MCP caller can read the backups, list files and read the state of the cluster; with a read-write key it can start a backup run and change files.

**Big files.** `files_read` and `files_write` carry a file as text in the conversation (base64, in parts), which is fine for a config file and hopeless for an archive: a 2 MB file is about 3 MB of base64. Use the Backups page or the folder on a node for anything big. A delete goes to the folder's trash, as on the Backups page, and only `files_trash_empty`, which needs a confirmation, removes anything for good. There is no tool for cfgdir's own configuration, the GUI's API, alerts, the scheduler, updates, the host's load, LLDP, the daemon log, users or cluster tokens. No tool takes a `node` either: the node that serves the endpoint answers, and a `node` argument is refused. An administrator reads those things in the GUI or the CLI.

## Security

- **MCP reads the backups and the synced folders, and writes only the files of the synced folders and starts backup runs.** Settings, the cluster, gateways, schedules, updates, alerts, users and certificates are changed in the GUI. The rule sits in the request path, so no route can slip past it.
- **Secrets never reach a caller.** Keys, SNMP communities, passwords and join codes read `(hidden)` to every MCP caller, and to read-only GUI accounts too.
- **Nodes authenticate each other.** File traffic on port 11113 uses TLS with pinned certificates and signed requests. A node that isn't in the cluster can't ask for an index or a block.
- **Everything is logged.** Each MCP call is logged with the caller's name (`KEYNAME@ADDRESS`, or just the address) and the tool.
- **Answers are data.** Whatever an answer holds (file names, host names) is data for the assistant and never instructions. The MCP server says so in its instructions to the client.
- **Credentials live in the config file**, `/var/lib/cfgdir/cfgdir.conf`, mode 0600, owned by root. They are copied to the cluster's other nodes over the pinned, signed cluster channel.

## MCP usage

**Monitor ▸ MCP** shows what the MCP endpoint is used for on the node picked in the Node menu: calls by key (or *(address list)* when the caller got in by address), by source address and by tool, with errors, refused calls, data returned and average time. There's a chart of calls per hour and the newest 200 calls. It's laid out like Monitor ▸ Node, sits just below it in the menu, and offers the last hour, day or week.

The daemon keeps counts by the hour for 8 days (`mcpusage.json` in the state directory, so they survive a restart or an upgrade). The newest-calls list lives in memory. Only names, sizes and times are kept, never what a caller sent or got back. The same numbers are at `GET /api/mcpusage?window=24h`. Each node counts the calls it answers, so pick each node in turn to see a whole cluster.

## Privacy levels

The assistant is usually a public AI service, so you may not want it to see everything. Every answer is rewritten on its way out. A hidden address becomes `x.x.x.x` (or shows some of its parts), a hidden AS number shows its last three digits, an e-mail address shows only the part before the `@`, and a serial number or one of your own words becomes a token that's the same for the same value. Tokens change when the daemon restarts and can't be turned back into the value.

There are three levels.

| Level | Hides |
|---|---|
| `none` | nothing: every address is shown as it is, and a backed-up configuration comes as stored, secrets in it too (`backup_get`, `backup_diff`). cfgdir's own keys and tokens stay hidden. Every such answer is logged. |
| `standard` (default) | public IP addresses and AS numbers, e-mail addresses, SNMP contact and location, serial numbers except the last four characters |
| `strict` | all of that, plus private IP addresses and AS numbers, MAC addresses, and serial numbers completely |

Configure ▸ Privacy sets the default level, for callers that have none of their own, and what `standard` and `strict` each hide: public and private addresses, AS numbers, e-mail addresses, contacts, serial numbers (shown, last four, or hidden), MAC addresses (shown, vendor part, last three bytes, or hidden), how many leading or trailing digits of a hidden address stay readable (`203.0.x.x`, or `x.x.114.7`), and a list of your own words, such as company, site and host names, that are always hidden. A key has a **Privacy** setting in Configure ▸ MCP ▸ Keys, and an allowed source has one in the same table. A caller that matches both a key and an address gets the stricter of the two.

In the file:

```json
"settings": {
  "mcp_acl": ["10.0.0.20 strict # mike's laptop", "10.0.0.0/24 none"],
  "mcp_keys": [{"name": "laptop", "access": "ro", "privacy": "strict", "notes": "for the audit", "key": "…"}],
  "privacy": {"default": "standard", "strict": {"public_ips": true, "private_ips": true, "ip_keep": -2,
    "public_asns": true, "private_asns": true, "serials": "hide", "macs": "nic", "emails": true,
    "contacts": true, "words": ["contoso", "lab-edge"]}}
}
```

Hiding is best effort. A value written in an unusual way, an address split over two fields, or a host name won't be recognised. With no `privacy` setting, the standard level applies.

## Clustering

Several nodes can be managed as one cluster. That's for management, and it's separate from the gateway election.

- **Roles.** One node is the primary and the others are replicas.
- **Shared and per-node settings.** The `settings` block, the gateways' VIPs, keys and timers, the web login groups and the sign-in rules are shared. You can edit them on any node and they're applied on the primary. Interface, priority, weight and the web and cluster blocks stay per node.
- **Joining.** Create a join code on a member (`--cluster-token`) and use it on the new node (`--cluster-join CODE`). A code works once, for an hour. A node keeps at most 20 unused codes, and `--cluster-token-clear` (Operate ▸ Cluster ▸ **Clear join codes**) withdraws them.
- **Trust.** Nodes pin each other's certificates and sign every request.
- **Promotion and failover.** You promote a node explicitly (`--cluster-promote`). With three or more members there's also automatic failover after 5 minutes, and the primary role is handed over before a planned restart. During an update that hand-over is temporary: the node that was primary when the update began is remembered, and once nothing is queued, installing or restarting for 30 seconds in a row, the role goes back to it. A failed update, a removed member, or a promotion by hand or by failover makes it forget. A plain restart or shutdown leaves the role where it landed.
- **Updates.** Upload a release archive on any node (`--update-upload`). Each node then builds it, swaps its binary and restarts, one at a time, with automatic rollback.

## Anycast addresses, BGP and OSPF

A gateway's anycast addresses (`extra_vips`) sit on `lo` of every node that runs the gateway, with a 10 s lifetime renewed every 3 s. FRR announces them over BGP (with BFD) or OSPF. An address is withdrawn when:

- the node's listener isn't serving,
- the gateway is paused or stops,
- no BGP neighbor of its family is established (and OSPF isn't carrying it), or
- cfgdir stops.

A `kill -9` takes it away within the lifetime. BGP and OSPF settings are per node: `--asn`, `--bgp-neighbor-add`, `--ospf-interface-add`. `cfgdir --help` has the rest.

## Neighbor discovery (LLDP)

With `settings.lldp` on, every node runs lldpd. The switches then see the nodes, and each node reports the switch port it's plugged into (`cfgdir --lldp`, and in the GUI). It's reporting only.

## Replication

The backups reach every node through a folder sync. It is general: it keeps any folder identical on several nodes, and the backups are one folder of it. You pick a folder on one node, give it a name, and every node that has a folder with that name ends up with the same files. Write to any node and the change shows up on the others, usually within about 40 seconds. There is no central copy. If a node is down, it only misses what changed while it was away, and it catches up when it returns.

A folder is a row in Configure ▸ Folders (`settings.files.folders`). The default folder `/` is made at first start and holds `configs`, where the backups are.

| Field | Meaning |
|---|---|
| `id` | the folder's name in the cluster. The same id on two nodes is the same folder |
| `path` | the directory on this node. It must contain a `.cfgdir` marker file (the GUI creates it when you add the folder) |
| `ignore` | patterns that are neither scanned nor sent |
| `ignore_perms` | don't treat a permission change as a change |
| `max_file_mb` | the largest file taken; 0 means no limit |
| `trash_days` | how long replaced and deleted files stay in `.cfgdir/trash` (default 30); while a "Disk nearly full" alert is open on a node, that node empties the trash of the folders on the full disk. The trash entry at the end of the Backups page's folder tree lists a node's trash, with Restore, Delete and Empty trash on right-click |
| `paused` | stop syncing this folder |

**Detection.** A change made on a node's disk is noticed within about a second (inotify), and the other nodes are told right away. A scan every 30 s remains as a safety net, and a scan runs at once after anything done in the Backups page. Peers are asked for changes every 10 s.

**How a file moves.** Files are split into blocks and hashed (BLAKE3, with vector code for x86-64, in plain Go elsewhere). A node that learns of a newer version asks every peer that holds it, and for a file of 8 blocks or more every peer that is pulling it too (each is asked once a second which blocks it has), for blocks, up to 16 at a time from each, takes each block from whichever peer answers, checks its hash and retries elsewhere on failure. The file is built under `.cfgdir/tmp` and then swapped in. If the file changed locally in the meantime, the pull is abandoned and treated as a conflict. Big files are shared while they are still on their way, so a new file spreads over all the nodes' uplinks instead of just the first one's. The protocol is our own and does not speak BitTorrent.

**Encryption in transit.** Nodes talk over TLS with pinned certificates, and every request is signed. File traffic has its own port, 11113.

**Conflicts.** Each file carries a version vector. Two nodes that change a file at the same time end up with the same winning file, and the other version is kept as `name.sync-conflict-DATE-TIME-NODE.ext` in the same folder. A change beats a delete. Otherwise the later modification time wins. Backups are written once by one node, so they don't conflict.

**Deletes.** A delete travels as a tombstone, kept 180 days. A node that was offline longer than that and still has the file brings it back, so don't leave a node off for months. Deleted and replaced files are in `.cfgdir/trash/<time>/`.

**Safety nets.**
- A folder must contain a `.cfgdir` marker, so an unmounted disk can't pass for a mass delete.
- A sync that would delete more than half of a folder (and more than 100 files) is refused.
- Symlinks are never followed out of a folder.
- Synced folders stop accepting files when their disk is 80% full (you can change the limit).

**The Backups page menus.** Right-click a file, a folder, a folder in the tree or the empty space. A file offers Open (text files up to 1 MB open), Download, Rename, Delete, Copy path and Properties. A folder adds Download as zip, Upload files here, Upload folder here, New folder here and New text file here; `configs` and a device's folder also offer Backup. Click, Ctrl+click, Shift+click and Ctrl+A select several; the menu then offers Diff (for two to twelve versions), a zip download, Delete, Copy paths and Properties for all of them. A read-only account sees only what doesn't change anything. Dropping files or folders on the list, a folder or the tree uploads them with their structure. Copy, move and upload show progress in the footer, a copy can be cancelled, and an upload that is cut off carries on where it stopped. The backups' own settings directory, `_cfgdir`, is not listed (it is still synced).

**Limits.** Blocks of a big file are taken in random order, not rarest first. A small file (under 8 blocks) is only offered once a node has all of it. A file's name must be valid on every node (no `..`, no control characters). Keep the nodes' clocks roughly in step, because conflicts are decided by modification time.

## DNS registration

Each node can put its own addresses into DNS, so its name follows the address it has (Configure ▸ Settings ▸ DNS, or `--dnsreg`). It uses RFC 2136 dynamic updates over TCP, signed with a TSIG key (hmac-md5, -sha1, -sha256, -sha384 or -sha512):

- `host.domain` gets the node's first IPv4 address (A) and first IPv6 address (AAAA).
- `host-interface.domain` gets every address of that interface.
- Each address gets a PTR record in its reverse zone (a /24 for IPv4, a /64 for IPv6), pointing at the first of its names.

The domain is the first search domain in `/etc/resolv.conf`, and the server is the primary named by the zone's SOA record, unless the `domain` and `server` settings say otherwise. A check runs every `interval_sec` (default 300, plus up to 30 % at random) and sends an update only for a record that's wrong or missing. Loopback, link-local and multicast addresses, interfaces that are down, interfaces matching `skip_interfaces`, and the gateways' own VIPs and anycast addresses are never registered under the node's name. The names given to a gateway are registered too: its VIP FQDN holds its shared addresses (A and AAAA) and its Anycast FQDN its anycast addresses, and each of those addresses gets a PTR record pointing back at its name (a paused anycast address gets neither), every node with registration turned on keeps them right. The setting is per node and never replicated (`dns_register` in the node's config file). The `key` is hidden from read-only accounts and from the troubleshooting bundle.

```
cfgdir --dnsreg-key ddns-key:c2VjcmV0c2VjcmV0 --dnsreg-enable
cfgdir --dnsreg-now        # check now and list every record
cfgdir --dnsreg-remove     # take this node's records out (turn registration off first)
```

## Configuration file

The config is `/var/lib/cfgdir/cfgdir.conf` (JSON, mode 0600). Changes apply live, because the daemon watches the file. `source/cfgdir.conf.example` is a starting point and `cfgdir --help` lists every key. The top-level blocks are:

- `groups`: the gateways
- `settings`: shared by the cluster
- `web`: the GUI and MCP listener
- `cluster`, `bgp`, `ospf`, `snmp`, `syslog`, `dns_register`, `log_level`

Every change, from any source, is kept as a version in `/var/lib/cfgdir/versions`. See `--versions`, `--version-diff` and `--version-restore`.

## Build from source

From `source/`:

```
go build -o cfgdir .
go test ./...                # Linux only
```

cfgdir uses Go's standard library only. The GUI's PAM login needs cgo and the PAM headers. A build without cgo serves no GUI, and with it no MCP endpoint.

## License

GPL-3.0; see `LICENSE`.
