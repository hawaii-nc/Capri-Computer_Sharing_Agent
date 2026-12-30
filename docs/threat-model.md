# Threat model

Two people have something to lose: the **host owner**, who lends a computer, and the **Capri owner**, whose memory and work are on their own computer. They may not trust each other. This page says what is protected, how, and what is not. "Test" names a test that checks it.

## Protecting the host owner

The agent may be buggy, or steered by text in a file it read. So the host app never relies on the agent behaving.

| Danger | What stops it | Test |
|---|---|---|
| Working without permission | The host rejects any job outside an active grant. Pairing alone allows nothing. | `test_nothing_is_allowed_before_pairing`, `test_denied_means_denied` |
| Asking for one thing, getting another | The host never grants more kinds of access than were requested, and jobs are checked against the grant. | `TestLimitsNeverGrow`, `test_owner_can_refuse_part_of_a_request` |
| Reading personal files | Only one fresh folder is mounted. The home folder isn't there to be found. | `test_canary_files_env_and_network` |
| Reading secrets from the environment | The container gets a fixed list of variables. | same |
| Sending data out | No network by default. With an allowlist, the job's only neighbour is a proxy that forwards to approved names, refuses private addresses and logs every try. Direct DNS is cut off. | same, `test_network_allowlist_blocks_and_logs`, `test_proxy_rules` |
| Tricking the host through result files | Links and special files are never followed or accepted. | `TestResultsNeverFollowLinks`, `TestUntarRefusesTricks` |
| Damaging a project | Jobs get a copy. The diff is made from a second copy they can't touch. Nothing is written back without a click, and not if the file has changed since. | `test_continue_a_project`, `test_patch_refused_if_the_file_changed_meanwhile` |
| Picking up passwords inside a project | `.env`, keys and similar names are left out, by name only. | same |
| Not stopping | Time limits, an expiry timer and a stop button that kills containers directly. | `test_expired_permission_stops_the_job`, `test_kill_switch_mid_job` |
| Another website pressing Allow | The page needs a random token and checks the address, origin and a custom header. | `test_consent_page_is_locked_down` |

**What is left over**

- **Container escapes.** A kernel or Docker flaw could let a job out. A virtual machine per job would be stronger. Docker Desktop on Windows and macOS already puts a VM in between; Linux doesn't.
- **The Windows safety box** keeps Blender renders, training and Python programs away from the owner's files and the network. It relies on Windows (AppContainer), so a flaw there could let a job out.
- **The fallback tier** runs as the owner's user. It can read their files and use their network. It is off unless ticked. On Linux and macOS it doesn't enforce memory or CPU limits either.
- **Allowed sites can receive data.** If you allow a site, a job can send it anything the job can see.
- **Secrets under ordinary names.** A password in `notes.txt` inside the chosen folder is copied, and may be sent to the model.
- **Approved code changes run as you.** Read the diff. Tests passing doesn't mean the change is safe.
- **The GPU driver** is a large piece of trusted code that a GPU job talks to directly.
- **Disk use** is checked every 2 seconds, not enforced by the kernel.
- **The audit log** shows edits in the middle. Someone with access to the account can still delete it, cut its end or rewrite all of it.

## Protecting the Capri owner

| Danger | What stops it | Test |
|---|---|---|
| Someone listening or in the middle | TLS 1.3 both ways, devices pinned at pairing, six digits compared by people with a commitment so they can't be searched for. | `test_vectors`, `test_pairing_mismatch_is_refused` |
| A stranger's computer sending commands | Messages from an unpaired host are ignored. | `test_stranger_cannot_push_messages` |
| A host reading Capri's memory | Memory never leaves your computer, except notes marked shareable, and then only inside planning prompts. | `test_plain_words_planned_by_the_host_model` |
| Losing work | Saves are hashed, written fully before they count, and older ones kept in case the newest is damaged. | `test_saves_survive_damage`, `test_unplug_and_resume` |
| A model's bad output | Plans are reduced to known tasks with bounded settings. | `test_model_output_is_untrusted` |

**What is left over**

- **The host sees everything it computes on**: code, data, weights, prompts, results. Encryption on the wire doesn't change that. Don't send a task to a computer whose owner shouldn't see it.
- **A host can lie.** It can return a wrong model or fake metrics, and a save from a bad host is carried to the next one. Capri checks that files arrived intact, not that they are true. Check important results on your own computer or a second host.
- **Saves are loaded by the job.** PyTorch saves are read in its weights-only mode, inside the sandbox.
- **A stolen computer** gives up its key, memory and saves. Forget it on every host. Encrypting the disk would help and isn't set up here.
- **Capri's own page** uses plain HTTP. Keep it on your own computer or behind SSH.
- **Direct-cable auto-confirm relies on `169.254.x.x`.** When the host's peer IP starts with `169.254.`, Capri skips the local **Connect** click so direct-cable pairing only requires **Allow** on the host. On any shared network without DHCP that falls back to `169.254.x.x`, another host could pair without a local click.
- **USB goes both ways.** A computer you plug into can also try to attack yours over that network link. Only SSH and Capri's port should be open on it.

## Not claimed

Capri is not private in any absolute sense, has not been reviewed by a security professional, and should not be used for medical, legal or other regulated data.
