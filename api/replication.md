# Vault replication protocol

Obsidian replicates its local PouchDB database with `/api/v1/vaults/{id}/sync`. Send the Reka bearer token to this origin and path. The API verifies vault ownership, maps the vault to a CouchDB database, and supplies its own CouchDB credentials upstream. The client uses CouchDB revision semantics, including conflict branches and tombstones.

| Path relative to `/sync` | Methods | Purpose |
| --- | --- | --- |
| `/` | `GET`, `HEAD` | Read database information |
| `/_changes`, `/_all_docs` | `GET`, `POST` | Read revisions and changes |
| `/_revs_diff`, `/_bulk_get`, `/_bulk_docs`, `/_ensure_full_commit` | `POST` | Exchange and persist revision batches |
| `/_local/{checkpoint}` | `GET`, `PUT`, `DELETE` | Track replication progress |
| `/{markdown-path}` | `GET`, `HEAD`, `PUT`, `DELETE` | Read or change an Obsidian note revision |

For an active note, `_id` is its vault-relative Markdown path and `note_id` is its stable Reka identifier. Keep `note_id` when a note is renamed. `content` holds the Markdown, `_rev` identifies the CouchDB revision, and `_deleted` marks a tombstone. PouchDB handles the revision tree and the plugin materializes divergent content as conflict files.

The API accepts up to 5,000,000 bytes of Markdown per note and up to 100 documents in a bulk write. The total request limit is 32 MiB. Write batches carry Markdown documents or tombstones. CouchDB supplies upstream status codes and response formats. The proxy returns plaintext errors for invalid input, forbidden operations, and temporary storage failures.

See the [Obsidian plugin guide](../docs/obsidian.md) for client storage and conflict handling.
