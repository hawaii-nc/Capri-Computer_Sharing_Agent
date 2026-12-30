# Capri protocol, version 1

This is the contract between Capri (`capri-pi`) and the host app (`capri-host`). `vectors/` holds test cases that both test suites run, and `schema.json` describes every message body.

## Connection

| | |
|---|---|
| Who listens | Capri, on TCP 47800. It announces itself as `_capri._tcp` over mDNS. |
| Who dials | The host. It never opens a port, so it needs no firewall exception and no admin rights. |
| Encryption | TLS 1.3 only, ALPN `capri/1`. After the host dials, **the host takes the TLS server role** and Capri the client role. Both present a certificate. |
| Identity | Each side has a P-256 key and a self-signed certificate made on first run. A device is identified by the SHA-256 of its certificate (DER). There is no certificate authority: trust comes only from pairing. |

The roles are split this way because the TCP direction is chosen for the host's firewall, and the TLS direction because Python's standard library can't accept an unknown client certificate for checking afterwards.

## Frames

```
4 bytes   header length, big-endian (max 4 MiB)
N bytes   header, UTF-8 JSON: {"v":1,"type":"job.submit","id":"…","re":"…","body":{…},"blob":1234}
M bytes   attachment, exactly "blob" bytes (max 256 MiB; 0 until paired)
```

`re` is the `id` of the message being answered. A receiver that sees another `v` closes the connection. Either side may send `ping`; the other answers `pong`. The host pings every 4 s and both sides give up after 15 s of silence, so a pulled cable is noticed within 15 s.

## Pairing: compare six digits

1. When the host connects to an unpaired Capri it has not already declined, the host starts pairing automatically with `pair.invite` (or the owner presses **Pair with it** later).
2. Capri picks a random 32-byte `nP`. Capri → `pair.start {commit}` where `commit = SHA256("capri-pair-commit-v1|" fpPi "|" fpHost "|" nP)`.
3. Host → `pair.nonce {nonce: nH}`.
4. Capri → `pair.reveal {nonce: nP}`. The host checks the commitment and prompts its owner (**Do you want to connect?**).
5. Both compute `SHA256("capri-pair-code-v1|" fpPi "|" fpHost "|" nP nH)`, first 8 bytes as a big-endian integer, mod 1,000,000.
6. On a direct cable (`169.254.x.x` link-local peer address), Capri confirms automatically once the code is computed so only **Allow** on the host is required; on Wi-Fi or routed LANs, a person confirms on both sides (**Allow** / **Connect**). Each sends `pair.confirm`, and when both have confirmed, each stores the other's fingerprint.

`hello` may include `"computer"` (the hostname of the device running Capri) so the host owner can tell which device is asking. Someone in the middle has two different certificates in play, so the two codes differ. The commitment in step 2 means they can't search for a matching pair of nonces: they get one guess in a million per attempt, and a failed attempt is visible to both people.

## Messages after pairing

| Message | From | Purpose |
|---|---|---|
| `host.info` | host | OS, cores, memory, GPUs, available isolation. A GPU with `train: true` can train in the safety box; `card_note` says why an NVIDIA card can't. Sent only to paired devices. |
| `status {thinking}` | Capri | Drives the character only. |
| `grant.request {purpose, tasks, limits}` → `grant.result` | Capri | Ask the owner. The answer carries the limits that were actually approved. |
| `grant.release {grant_id}` | Capri | Give a permission back early. |
| `grant.revoked {grant_id, reason}` | host | It expired, was ended, or the kill switch was pressed. |
| `job.submit` + tar → `job.accepted` or `job.rejected` | Capri | Run one job under a grant. |
| `job.progress`, `job.log` | host | Live updates. |
| `job.checkpoint {seq, sha256}` + tar | host | A save Capri can resume from. |
| `job.result {status, exit_code, …}` + tar | host | Final state and output files. |
| `job.cancel {job_id}` | Capri | Stop it. |
| `patch.collect {grant_id, job_id}` → `patch.result` + diff | Capri | Turn the working copy into a diff and queue it for the owner. |
| `patch.reviewed {state}` | host | The owner applied or rejected it. |
| `model.chat {grant_id, model, messages}` → `model.result` | Capri | Use the owner's local model, if approved. |
| `pair.forgotten` | either | Trust was removed. |

A grant holds `cpus, memory_mb, disk_mb, minutes, gpu, network[], model, workspace, images[], tier`. The host rejects any job that goes beyond it. The owner can change the numbers, but the host never hands out a kind of access Capri did not ask for.

## Inside a job

The job starts in a folder with `in/`, `out/`, `ckpt/` and, if approved, `repo/`. Paths are relative, so the same job runs in a container, in the fallback tier, and on your own computer itself. A job reports by printing one line of JSON:

```
CAPRI {"progress":0.4,"message":"epoch 4","metrics":{"accuracy":0.93},"checkpoint":true}
```

Every value in `metrics` has to be a number. A line with anything else in it is treated as ordinary output, so a finished `file` named on it would only arrive at the end.

`checkpoint: true` means `ckpt/` is complete and may be sent. Write files under a temporary name and rename them first. On resume, `ckpt/` already holds the last save.

Archives may contain only plain files and folders. Links, devices, absolute paths and `..` are refused in both directions.

## Big files (host 0.4)

A host that sends `"transfer": 1` in `host.info` takes job inputs in pieces and returns results one file at a time.

| Message | From | Body | Attachment |
|---|---|---|---|
| `file.offer` | Capri | `grant_id`, `sha256`, `size` | |
| `file.have` | host | `offset`: how much it already holds | |
| `file.part` | Capri | `grant_id`, `sha256`, `offset` | up to 4 MB |
| `file.done` | Capri | `grant_id`, `sha256` | |
| `file.ok` | host | | |
| `job.file` | host | `job_id`, `path` under `out/`, `offset`, `size`, `sha256` on the last piece | up to 4 MB |

`job.submit` then lists `files` (`path`, `sha256`, `size`) and sets `stream`. A job announces a finished result by
printing `CAPRI {"file": "out/name"}`. Received inputs count against the approved disk space, and are deleted when
the permission ends, except after a disconnect.

## Standing rules (host 0.5)

An owner can set hours and limits once for a paired Capri, on the host's own page only. A `grant.request` that fits the
safety box and the rules is approved without a question. Outside the rules `grant.result` has `status: "later"`, a
`reason` and `retry_at` (Unix time); nothing is shown to the owner. A job ended by the rules stops with the reason
"outside the hours set on this computer" or "someone is using this computer", and may be asked for again. The host sends
`host.info` again when the rules change.

## Other networks (host 0.6)

Capri may send `away.offer` `{addr}`: where it can be reached on its owner's Tailscale network (100.64.0.0/10 only). The
host does nothing until its own owner agrees. It then joins that network from inside the host program and sends
`away.state` `{state, url}`; `url` is Tailscale's sign-in link for Capri's owner to approve. Capri only shows links on
login.tailscale.com. The host dials the offered address when it has no other connection, and hangs up unless the other
end has the exact key it paired with. Nobody new can pair with a host over Tailscale. Frames, TLS and permissions are unchanged.
