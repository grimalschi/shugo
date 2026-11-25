# The project's code in a sandbox

How Shugo runs where the code of a project is not trusted. The decisions and the host's rules are in [Runtime in a sandbox](../runtime-sandbox.md); this is what is done of them and what is not.

| What | State |
| --- | --- |
| `serve` opens the store only for reading, in place | done, November 25, 2026, not committed |
| A file that is changing is not read, and what was read while it changed is read again | done, not committed |
| The schema of a store and of a search index is checked before SQLite sees it; no map into memory | done, not committed |
| Every file is opened from the folder of the site: no link leads out of it, and a folder put in place of another is seen | done, not committed |
| Limits of a request | done, not committed |
| Landlock in `shugo serve -sandbox` | implemented for a single project. [Runtime in a sandbox](../runtime-sandbox.md#landlock) |
| Many sites in one `serve`, with limits for each | deferred to a separate branch |
| Creai deployment | deferred to a separate branch. [Open questions](../runtime-sandbox.md#creai-deployment) |
| Pictures in a child process | not done |
| Export in the sandbox mode | not needed: it is not used there |

## Set aside

- **A copy of the store** into a folder the sandbox cannot reach, `_serve/`, checked before it is shown, with the links removed, in its place only if the check passes. The check of a copy was to read the store of 100,000 products in about 0.6 s at every change. Reading in place made it unnecessary.
- **Sending changes** from the sandbox to a store of the server's own (`publish`), which costs 6–8 ms for a price at any size. It is not needed either; a draft is in the history of the thread.
- **A sandbox per site for `serve`**: about 100 MB for a running site against 37 MB without one. One `serve` shows them all instead.
- **SQLite through WebAssembly** (`ncruces/go-sqlite3`): every access to memory is checked, but a connection in the hands of a stranger can map a file over the memory of another, and nothing switches the ordinary file system off. modernc stays.
- **The prototype of 23 November**, `shugo work`, which ran Shugo inside one command and asked the outside for the data.
