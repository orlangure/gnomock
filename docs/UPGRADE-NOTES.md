# Upgrade notes

These notes are for the release that follows v0.32.0. It updates Go, every Go
dependency and the default image of every preset. Most callers only notice
newer servers. The items below can change behavior or break a build.

## What you may need to change

1. **Go 1.26 or newer is required** (`go 1.26.0` in `go.mod`).
2. **Every preset default moved to a newer version** (see the table at the
   end). Code that doesn't call `WithVersion` now starts a newer server. Pin
   the old version with `WithVersion` to keep the old behavior.
3. **MongoDB 4.4 or newer.** The preset uses `mongo-driver/v2`, which doesn't
   support older servers.
4. **Init and healthcheck stop at the start timeout.** The SQL presets
   (postgres, mysql, mariadb, mssql, cockroachdb), redis (`WithValues`) and
   mongo (`WithData`) run with the context gnomock passes in. An init that
   runs past `WithTimeout`, for example a large `WithQueriesFile` migration,
   now fails with a context error instead of finishing late.
5. **`WithOptions` applies every field.** `Privileged`, `Cmd`, `Entrypoint`,
   `DisableAutoCleanup`, `UseLocalImagesFirst`, `Auth`, `HostMounts`,
   `ExtraHosts`, `Reuse`, `CustomImage` and `User` used to be silently
   ignored. Unset fields don't override options applied earlier. `Debug` and
   `ContainerName` still replace the existing values, even when unset.
6. **gnomockd applies most of these options too.** The JSON options `cmd`,
   `entrypoint`, `disable_cleanup`, `use_local_images_first`, `auth`,
   `extraHosts`, `reuse`, `customImage` and `user` now take effect. Two rules
   keep HTTP clients away from the Docker host (see the security section in
   [server.md](server.md)):
   - `privileged` and `host_mounts` are still ignored. Only Go code can set
     them.
   - For the `kubernetes` preset, which always runs privileged, `customImage`,
     `cmd`, `entrypoint` and `user` are ignored as well.
7. **Pull failures fail at pull time.** An unknown tag or a denied pull fails
   with `can't pull image: ...` and the daemon's message, not with a later
   `can't create container: ... No such image`. Update code that matches the
   old error text.
8. **Kafka.** `ZooKeeperPort` is deprecated. Kafka 4.x, the default, has no
   ZooKeeper, so the `zookeeper` port is exposed only for versions below 4.
9. **LocalStack.**
   - The default `4.14` is the last image that runs without an auth token, and
     it gets no more updates. 2026.x images need a token: use `WithAuthToken`,
     or set `LOCALSTACK_AUTH_TOKEN` in the environment of your tests.
   - Over HTTP the token has to be in the request (`auth_token`). gnomockd
     doesn't pass its own `LOCALSTACK_AUTH_TOKEN` to containers.
   - The `web` port (8080) is no longer exposed. Only images before 0.11.3
     used it. Starting one of those fails right away with an error. Versions
     from 0.11.3 on keep working.
10. **MySQL on arm64** uses `library/mysql`, the same image as amd64, instead
    of `mysql/mysql-server`. Tags that only `library/mysql` publishes (for
    example `8`) now work. Very old tags (before about 8.0.29) have no arm64
    image.
11. **k3s.**
    - Kubernetes 1.35 and newer, including the default, need a cgroup v2
      Docker host. On a cgroup v1 host, add
      `--kubelet-arg=fail-cgroupv1=false` to `K3sServerFlags`.
    - `K3sServerFlags` are passed to k3s as arguments. They are split on
      whitespace as before, but shell syntax in a flag (quotes, `;`,
      variables) is no longer interpreted.
12. **Splunk.** The default is `10.4`, not `latest`. `WithLicense(true)` also
    accepts the Splunk General Terms, which Splunk 10 requires.
13. **SQL Server 2017** creates a certificate that Go 1.23 and newer reject
    (`x509: negative serial number`), so the container never becomes healthy.
    Run your tests with `GODEBUG=x509negativeserial=1`, or use 2019 or newer.
14. **InfluxDB** supports 2.x only. The floating `latest` and `alpine` tags
    may point to v3, so pin a 2.x tag.

## Smaller behavior changes

- **Postgres timezone.** `TZ` is passed only when `WithTimezone` is used.
  Before, an empty `TZ=` was always passed, which current images turn into the
  server timezone `UNIVERSAL0`.
- **RabbitMQ.** RabbitMQ 4.3 and newer refuse transient non-exclusive queues
  by default. The preset allows them again through
  `RABBITMQ_SERVER_ADDITIONAL_ERL_ARGS`. If you set that variable yourself,
  your value replaces the preset's.
- **`WithUseLocalImagesFirst`** compares full image names. An image with the
  same path in another registry or namespace no longer counts as present.
- **`WithContainerReuse`** reuses only a container with exactly the given
  name. Before, a container whose name contained it could be picked.
- **Failed starts clean up.** A container that was created but didn't start
  is removed, except in debug mode.
- **Debug log.** With `WithDebugMode`, the logged config hides the registry
  `auth` string and the values of secret-looking environment variables (names
  containing `PASS`, `TOKEN`, `SECRET`, `KEY`, `AUTH`, `CREDENTIAL` or
  `ACCOUNTS`). The container still gets the real values.
- **gnomockd routing.** Routes, status codes and bodies of valid requests are
  unchanged. A wrong method still gets 405, now with a plain-text body and an
  `Allow: POST` header. Unclean paths (`//stop`) redirect with 307 instead of
  301.
- **gnomockd start errors.** The container logs in a `start-failed` error are
  capped: a line is cut after 64 KiB, and only the newest 1 MiB of lines is
  kept.

## New preset defaults

| Preset | Old default | New default |
|---|---|---|
| azurite | 3.34.0 | 3.37.0 |
| cassandra | 3 | 5.0 |
| cockroachdb | v25.1.6 | v26.3.5 |
| elastic | 8.13.0 | 9.5.5 |
| influxdb | 2.7.6-alpine | 2.9-alpine |
| k3s | v1.26.3-k3s1 | v1.37.2-k3s1 |
| kafka | 3.6.1-L0 | 4.3.1-L0 |
| localstack | 0.14.0 | 4.14 |
| mariadb | 10.5.8 | 12.3 |
| memcached | 1.6.9 | 1.6.45 |
| mongo | 5.0 | 9.0 |
| mssql | 2019-latest | 2025-latest |
| mysql | 8.0.22 | 9.7 |
| postgres | 16.2 | 18 |
| rabbitmq | 3.8.9 | 4.4 |
| redis | 6.0.9 | 8.10 |
| splunk | latest | 10.4 |
| vault | 1.13.0 | 2.2 |

The [README](../README.md#official-presets) lists the versions each preset is
tested with.
