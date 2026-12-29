# What released apps depend on

An app that is installed keeps working after the server was updated, however old the app is
(0.6.0 is the first version). These two files hold what that takes; the tests in
`server/internal/compat/` fail when a change breaks it.

- **`requests.json`**: the requests the apps send, one entry for each form or query with the fields a
  version knows. `TestReleasedRequests` replays each one against the current server: it has to succeed, and
  the server has to read every query parameter and form field by the name the app uses.
  - `app`: the first version that sends it. `<name>` is a value of the synthetic dataset, see the test.
  - `answers`, `type`, `redirect`: what the app reads from the answer.
  - `edits`: the entity a form saves and the only fields that may change. A field a newer version added
    and this form does not send has to keep its value. The test only notices a lost value that was there,
    so give the new field one in the dataset of the test.
- **`released.txt`**: the requests of `requests.json` as of the last release. `TestReleased` compares
  them: none may be changed or removed. Generated, never edited by hand. What the pages answer is in
  `../app-contract/`.

When an app starts to send a new action, field or query parameter, add an entry with the next version.
A missing action fails `TestActionsAreReplayed`; a missing field or parameter does not, and is not protected
until it is in the file. Do not change or remove an entry of a released version: change the server so
that it still accepts the request.

When the version in `package.json` is raised, record what the release promises from then on:

```bash
cd server && RECORD_APP_RELEASE=1 go test ./internal/compat -run TestReleased
```

Everything here is invented: "Example" names, documented example IBANs, meaningless amounts.
