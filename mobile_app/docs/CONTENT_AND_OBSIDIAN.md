# Content and Obsidian

Core provides the signed-in account's library. The mobile app reads and practices; the separate Obsidian plugin owns vault registration, publishing, renames and synchronization.

The plugin is implemented in [obsidian_plugin](../../obsidian_plugin/README.md), with an installable package, browser/PKCE sign-in, folder selection, reviewed publishing and optional automatic publishing. Connect it with the same Google account as Android. Publish completion acknowledges content ingestion; concept processing continues asynchronously.

| Read | Contract |
| --- | --- |
| `GET /api/v1/vaults` | Owned vault IDs and names |
| `GET /api/v1/vaults/{id}/notes?lifecycle=all` | Stable note IDs, exact relative paths, metadata and cursor |
| `GET /api/v1/notes/{id}/content` | Current revision ID, original UTF-8 content, word count and extraction state |
| `GET /api/v1/vaults/{id}/concepts` | Current active concept definitions, source note/revision, terms, anchors and schedule metadata; `next_cursor` pagination |

Readers load content separately and support retry. Markdown and related-note links navigate within the fetched library. Metadata preferences persist through Core. Concept links resolve by source-note ID to disambiguate identical titles.

The app opens the original using `obsidian://open?vault=<encoded-name>&file=<encoded-relative-path>`. Spaces, folders, Unicode and optional headings are encoded independently. Current Core vault `name` supplies the original vault name; the plugin must keep that value accurate.

The destination vault must exist in Obsidian on the current Android device. Google account identity and server metadata do not install or synchronize local files. If Android cannot open the URI, Reka preserves the reader and offers a copyable link. Android accepting a handoff does not establish that Obsidian found the destination file.

Standard web links open only after a tap. Mobile does not request local-vault file access, edit source content, create vaults, or upload documents. URI construction, relative links, duplicate-title sources, and unavailable Android handlers are covered by tests.
