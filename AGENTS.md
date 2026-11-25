# Shugo development instructions

## Development commands

On the shared Linux development host, run Shugo builds and exports, `go test`, browser tests, and other memory-intensive commands in a dedicated `systemd` user scope. Limit each scope, including every child process, to 4 GiB of memory and zero swap. For a one-off command, set a timeout with a 15-second kill grace period.

```sh
systemd-run --user --scope \
  -p MemoryMax=4G -p MemorySwapMax=0 -p OOMPolicy=kill \
  -- timeout --kill-after=15s 10m bin/shugo build examples/spa
```

Use the same scope and memory limits for development servers and watchers. Omit `timeout` for those long-running commands. Keep the browser process in the scope when running browser checks.

If the scope fails to start, stop and report the error. If a command reaches the memory limit or times out, report which command failed and investigate before retrying. Apply these limits to processes you launch for your task.
