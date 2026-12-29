# The Go server

Kept as one program: the API, the web app and the scheduled work in a single binary of about 40 MB. It needs no
runtime, no Node and no Bun on the machine, and its Docker image holds nothing but the binary.

It is what `ghcr.io/orellbuehler/kept` runs. The server of `../src`, on Bun, came before it and is published with `-bun`
behind the tag; it stays as it was in 0.10.0 and gets nothing new. Both work on the same data: the same SQLite file or PostgreSQL database, the same uploaded files, the
same environment variables, the same sign-ins and API tokens. Stop one server, start the other, in either direction.
**Never run both on one database at the same time**, and make a backup first, as before any update.

## Run it as a single binary

With [Bun](https://bun.sh) and [Go](https://go.dev) to build it:

```bash
bun install && bun run build:spa
cd server && CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o kept ./cmd/kept
openssl rand -base64 32 > secret.key
KEPT_SECRET_KEY="$(cat secret.key)" ORIGIN=http://localhost:3000 ./kept
```

Then open http://localhost:3000. The database and the files are in `data/`, and `secret.key` protects the secrets in
the database: keep both. `ORIGIN` is the address people open; without it the server expects to be behind HTTPS. The
other settings are those of the [main README](../README.md#run-it).

`GOOS=linux GOARCH=arm64 go build …` builds for a Raspberry Pi. `kept version` prints the version, `kept health` asks
the running server whether it is well and `kept reset-password <username>` sets a new password.

The image is built from the root of the repository: `docker build -t kept .`

## Memory and temporary files

The server itself takes about 40 MB. Reading a PDF bill runs in a second process, which takes up to 250 MB for less
than a second and is gone afterwards. The first PDF after an update takes about 5 seconds and 400 MB: that is when the
PDF reader is compiled. The result (30 MB) is kept in the directory for temporary files, so with a read-only file system
give the container a `/tmp` (`--tmpfs /tmp`), and do not limit its memory to less than 512 MB.

## Working on it

`CLAUDE.md` beside this file describes how the code is laid out, how to make a change and how to run the tests. They
replay what the server of 0.10.0 answered (`parity/recording.db.gz`), so nothing that worked then breaks unnoticed.
