# Shugo development

## Resource limits for development commands

Run memory-intensive commands you launch from your Shugo thread in separate
`systemd` user scopes. This includes builds, exports, `go test`, and browser
tests. Set `MemoryMax=4G`, `MemorySwapMax=0`, and `OOMPolicy=kill` to limit each
command and its child processes to 4 GiB of RAM with no swap.

For one-off jobs, set a timeout appropriate to the command and allow 15 seconds
before forcing it to exit.

```bash
systemd-run --user --scope \
  -p MemoryMax=4G -p MemorySwapMax=0 -p OOMPolicy=kill \
  -- timeout --kill-after=15s 10m bin/shugo build examples/basic
```

For a dev server or watcher, use the same scope properties and omit `timeout`.
If the scope fails to start, stop and report the error. If a command hits the
memory limit or times out, report which command failed and investigate before
retrying.
