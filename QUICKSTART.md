# Quick start

From nothing to a folder shared between two nodes.

## 1. Install

```
tar xzf cfgdir_v1.tgz && cd cfgdir
sudo ./install.sh --add-user "$USER"
```

## 2. Create the gateway

In the web GUI (`https://NODE:11111`, signed in as the user you added): Topology ▸ **＋ New gateway**. The gateway is one shared address (its VIP) that the assistant uses. File transfer between nodes doesn't need it.

Or by hand:

```
sudo cp /usr/local/share/cfgdir/cfgdir.conf.example /var/lib/cfgdir/cfgdir.conf
sudo chmod 600 /var/lib/cfgdir/cfgdir.conf
sudo editor /var/lib/cfgdir/cfgdir.conf
```

Set:

- `groups[0].interface` and `vip4`: an unused address on that interface's subnet
- a long random `key`
- `settings.mcp_acl` to the address of the machine the assistant runs on

The daemon picks the file up by itself. Check:

```
cfgdir --show-gateways
cfgdir --canvas
```

## 3. Add another folder (optional)

Configure ▸ **Folders** ▸ right-click ▸ Add row: an id (`docs`, say) and a path on this node (`/srv/docs`). The directory is created with its `.cfgdir` marker. Files you put there are picked up within a second or two, and the **Backups** page (the first entry of the menu) shows them. There are no buttons: right-click anywhere in it to upload, rename, edit, delete or download as a zip, select several with Ctrl+click or Shift+click, and drop files or folders from your computer onto it.

## 4. Connect an assistant

Install a certificate the client trusts (`cfgdir --tls-install --cert-file F --key-file F`), then, for Claude Code:

```
claude mcp add --transport http cfgdir https://VIP/mcp
```

Ask it to `files_status` to see whether every node holds every folder, or to `files_list` a folder, `files_read` a file, or (with a read-write key) `files_write` one, or `files_mkdir`, `files_copy`, `files_move` and `files_delete` the tree.

## 5. More nodes

On a second node, install it the same way. Then run `cfgdir --cluster-token` on the first node and `cfgdir --cluster-join CODE` on the second (cluster port 11112). The gateway, the folder list and the access lists come across. Add the same folder id on the second node (its path may differ) and the files appear there. File transfer between nodes uses port 11113, so open it between the nodes.

Every node holds a full copy and fetches blocks from every node that has them. On links with high latency between nodes, raise the gateway timers (`hello_ms` 500, `hold_ms` 3000) so a slow link does not flip the gateway.


## Back up the network's configurations

1. Nothing to prepare for the storage: the backups are kept in the folder `configs` of the default synced folder, and reach every node you add (step 5).
2. Open **Configure ▸ Settings ▸ Backups**. Under **Logins** make a login for each kind of device (user and password, an SSH key, or for FortiOS the REST API key as the token), and under **Devices added here** add each device: name, platform, address and the login's name. No other program is needed.
3. Or use indir: make an MCP key in indir (Configure ▸ Monitoring ▸ MCP ▸ Keys), tag the devices to back up with `backup` there, and add this ConfigDirector to indir as a `cfgdir` device with a read-write key made under Configure ▸ MCP. indir sends the devices and the names of their logins; make those logins here under **Logins**. The two ways can be mixed.
4. Recommended: set a passphrase on the same page (12 characters or more). Keep it safe: each other node asks for it once when you open Backups on it.
5. **Back up now** on Monitor ▸ Backups, or wait for the scheduled task (Operate ▸ Scheduler). On the Backups page, `configs` then has a folder per device; select two versions, right-click and choose Diff.

The OpenSSH client (`ssh`) must be installed on the nodes. The first connection to a device learns its host key; a device marked insecure (in indir, or **No check** here) is not checked.
