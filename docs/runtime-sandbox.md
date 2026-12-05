# Runtime in a sandbox

How Shugo runs where the sites are written by their owners or by agents. The code of a project is not trusted and runs in a sandbox; the server runs outside. The ordinary runtime, without a sandbox, is in [Runtime](runtime.md).

Here **the host** is the server that starts the sandboxes and `serve`: Creai's.

## Decisions

The author of the project decided these on November 24–25, 2026.

- **The sandbox mode** is every command but `serve` running in Docker.
- **Code from the sandbox runs only in the sandbox.** The code of the pages, the tables of `data/`, the packages of `node_modules/`, Svelte and Tailwind run inside. What comes out of it is data, and the server only reads it.
- **One `serve -config` process can show several sites.** It uses the same read-only access to published output for each site. The optional Landlock policy is available for single-project serving. [Runtime](runtime.md#decisions)
- **`serve` opens the store only for reading, and nothing beside it.** It opens no journal, none of the files that SQLite keeps with it, and takes no lock. It sees an update when the update has ended. [How a store is read](runtime.md#how-a-store-is-read)
- **SQLite itself is trusted**, and stays modernc. A bug of SQLite on a file made for it is not defended against. SQL in a file and values of any length are no bugs of SQLite, and `serve` checks for them.
- **A request has limits**, inside the process of the server. [Limits of a request](runtime.md#limits-of-a-request)
- **The sandbox and the server run the same version of Shugo.** The host sets it for both, whatever version of the package `shugo` a project names.
- **Shugo is upgraded with `serve` stopped.** A short time without the sites is accepted.
- **For a single project, the host passes `-sandbox` to `shugo serve`.** The server applies Landlock before accepting requests and fails to start if it cannot apply the policy. [Landlock](#landlock)
- **Every site has an origin of its own.** This is the host's side; Shugo does nothing for it.
- **`export` is not used in the sandbox mode.**
- **Pictures are compressed outside, in a child process with limits of time and memory**, if libvips does it.

On such a host these take the place of two earlier decisions: of November 20, 2026, that everything Go runs is safe and can run outside containers, which stood in the [Runtime](runtime.md), and of November 21, that sandboxing is left outside Shugo ([Build pipeline](build-pipeline.md#decisions)).

With the store read where it lies, the decisions of November 24 about a folder `_serve/`, a copy of it, the removal of links from the copy and a check of it have no use. Nothing outside is copied, moved or checked: the host starts `update`, and `serve` reads the folder.

### Set aside

- **Sending changes** from the sandbox to a store of the server's own (`publish`): 6–8 ms for a price at any size. With the store read where it lies, it is not needed either.
- **A sandbox per site for `serve`**: about 100 MB for a running site against 37 MB without one. One `serve` shows them all instead.
- **SQLite through WebAssembly** (`ncruces/go-sqlite3`): every access to memory is checked, but a connection in the hands of a stranger can map a file over the memory of another, and nothing switches the ordinary file system off. modernc stays.
- **The prototype of November 23**, `shugo work`, which ran Shugo inside one command and asked the outside for the data.

### The host's rules

They are for Creai; Shugo does nothing for them.

- **The updates of a site run one at a time, and the host keeps the queue.** The lock of updates inside a project does not hold across sandboxes: on November 24, 2026, two gVisor sandboxes both took `_build/update.lock`, and the second failed with a disk I/O error when it committed. For the same reason a folder of a project is used by one sandbox at a time: a preview in `dev` and the published site have folders of their own.
- **The files of a preview are changed inside its sandbox.** `dev` in gVisor does not see a file that the host changed.
- **The host tells a preview when to take its data.** `dev` keeps its site and its own copy of the data in `_dev/`, and never writes `_build/`. It takes the data when it starts, every table from its source unless `_build/data.db` holds what the same code gave, and again for a table whose code changes. Otherwise it takes it on `shugo update -dev`, or `POST /_shugo/update` at its address, which the host keeps closed to visitors, as it keeps `/_shugo/status`. When and how often is the host's to decide. [Data of development mode](../spec/cli.md#data-of-development-mode)
- **The lists of a site are read with `shugo site`.** On the folder of a release it reads `_build/` as `serve` does and runs nothing of the project, so the host runs it outside the sandbox, as it runs `serve`. For a preview, `shugo site -dev` runs in its sandbox, beside `dev`. [The routes and paths of a site](../spec/cli.md#the-routes-and-paths-of-a-site)
- **The sandbox gets the project's environment, and only that.** The keys the tables of `data/` need come with the sandbox. The environment of whatever starts the sandbox stays outside: on November 23, 2026, a variable of the process that started an update showed on a page.

## What was found

On November 23–25, 2026, with runsc release-20261026.0, rootless:

- **Locks do not pass through gVisor.** A lock held inside is not seen outside, and the other way round; `/proc/locks` of the host holds none of it. The content of files is shared, the locks are not.
- **SQLite writes while it reads.** With a journal beside the database it rewrites `-shm` when it opens, even with `mode=ro`, and merges and deletes the journal when the last connection it knows of closes. With a writer in gVisor that is the journal of another: the writer saved versions 3, 4 and 5, reported success, and the store held version 2 after the sandbox was killed.
- **Reading only the file harms nobody**, and the writer is undisturbed. What is left is a file read while it changes: under 400 visitors a second, new code for 10,000 products gave 31 wrong answers in the moment it was written, among them four false 404, until `serve` left alone a file that had changed less than 50 ms before.
- **A map into memory kills the process** when the file is cut short under it; without one it stayed up through 12 s of random changes to the file.
- **A schema of a million tables** made SQLite parse for more than a minute, past any limit of time. `serve` looks at the schema first, and refuses one of 300,000 tables in half a millisecond.
- **A change of one price** takes 0.20–0.27 s in a new gVisor sandbox and 0.07–0.16 s without one, for 10,000 and 100,000 products alike.

## Landlock

`shugo serve -sandbox [folder]` applies Landlock before opening the store. The policy allows the process to open files and directories under the project for reading. It denies opening files elsewhere for reading, opening any file for writing, and executing files. Existing file descriptors such as stdout and stderr remain usable. On kernels before Landlock ABI 8, cgo builds also list their own `/proc/<pid>/task` directory to apply the policy across threads.

| What it hindered | How it is solved |
| --- | --- |
| Searches that sort much failed, for they wrote temporary files | SQLite sorts in memory; done |
| Files such as `.woff2` and `.rss` lost their media types, which are read from files of the system | `serve` loads the system MIME tables before applying Landlock |

The policy allows `_build/` to be rebuilt under the project directory. Restart `serve` if deployment replaces the project directory itself.

The kernel must enable Landlock ABI 3 or later. ABI 3 first appeared in Linux 6.2. On Linux, `python3 -c 'import ctypes; print(ctypes.CDLL(None).syscall(444, None, 0, 1))'` prints the ABI version or `-1` if the query fails.

## Creai deployment

Deployment will be handled in a separate branch. The following questions remain open.

1. Should Creai run `shugo build` for every site between stopping and starting `serve` when the store format changes? The new `serve` needs stores in the new format, and rebuilding one takes 2–40 s.
2. What network access and time, memory, and disk limits should Creai give a sandbox? Host networking let a sandbox reach a service on the host's loopback address. Packages installed as hard links let a write in one project change the package in another. Installing packages inside each sandbox was proposed to avoid that sharing.
