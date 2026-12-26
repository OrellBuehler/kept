# The Go server

Kept as one program: the API, the web app and the scheduled work in a single binary of about 40 MB. It needs no
runtime, no Node and no Bun on the machine, and its Docker image holds nothing but the binary.

It works on the data of the current server. The same SQLite file or PostgreSQL database, the same uploaded files, the
same environment variables, the same sign-ins and API tokens: stop one server, start the other, in either direction.
**Never run both on one database at the same time**, and make a backup first, as before any update.

It is built beside the current server until it has proved itself, and is not released yet.

## Try it

With Docker, from the root of the repository:

```bash
docker build -f server/Dockerfile -t kept:go .
```

Then put `kept:go` in the place of `ghcr.io/orellbuehler/kept` in your set-up; nothing else changes. The image has no
shell. A forgotten password is reset with `docker exec -it kept /kept reset-password <username>`.

Without Docker, with [Bun](https://bun.sh) and [Go](https://go.dev) to build it:

```bash
bun install && bun run build:spa
cd server && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o kept ./cmd/kept
KEPT_SECRET_KEY="$(openssl rand -base64 32)" ./kept
```

Keep that key: it protects the secrets in the database. `GOOS=linux GOARCH=arm64 go build …` builds for a Raspberry Pi.
`kept version` prints the version and `kept health` asks the running server whether it is well.

## Memory and temporary files

The server itself takes about 40 MB. Reading a PDF bill runs in a second process, which takes up to 250 MB for less
than a second and is gone afterwards. The first PDF after an update takes about 5 seconds and 400 MB: that is when the
PDF reader is compiled. The result (30 MB) is kept in the directory for temporary files, so with a read-only file system
give the container a `/tmp` (`--tmpfs /tmp`), and do not limit its memory to less than 512 MB.

## Working on it

`CLAUDE.md` beside this file describes how the code is laid out, how it is compared with the current server and how
to run the tests.
