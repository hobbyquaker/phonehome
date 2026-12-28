# Contributing

phonehome is one household's tool, shared as it is. This page says how this repository relates to its development, so
that you know what to expect.

## How this repository works

- **The development happens elsewhere.** The maintainer works in a private repository. This repository gets a few commits per released
  version, made from the source that the version was built from. That is why there are no feature branches here and the history is short.
- **A version tag publishes a release:** the container image `ghcr.io/hobbyquaker/phonehome` for amd64 and arm64, and a
  [release](https://github.com/hobbyquaker/phonehome/releases) with the Linux programs, their checksums and the section of
  [CHANGELOG.md](CHANGELOG.md).

## Problems and ideas

**Issues are welcome**: something that does not work, something that is unclear in the documents, an idea. Two things help everybody and are
easy to contribute:

- a **device that is not recognised**: its name in the DHCP lease, the manufacturer of its network card, and what kind of device it is
  ([internal/detect/devices.yml](internal/detect/devices.yml));
- a **service that is not named**: the host name and where it is documented whose it is
  ([internal/rules/services.yml](internal/rules/services.yml)). Every rule needs a source: what is unknown is said, not guessed.

**Look at what you paste.** Logs and pictures of phonehome describe your home: remove names, addresses and MAC addresses.

Please do not expect a quick answer or a promise. **Security problems** do not belong into an issue: see [SECURITY.md](SECURITY.md).

## Changes

Pull requests are read, and a good one is taken over gladly. Because every release replaces this repository's tree, **a pull request is not
merged here**: the change is carried over into the development repository, credited in the changelog, and arrives with the next version. For
anything larger than a fix, open an issue first; that saves work on both sides.

```sh
make check         # gofmt, go vet, type check and build of the page, licence notices
make race          # Go tests with the race detector; they play 40 days of an invented household
make e2e           # browser tests against the built program with the invented household
make fuzz          # after a change to a parser
make test-kernel   # after a change to the feeder: against the real kernel, in namespaces of its own
```

Go 1.27 and Node 24 or newer. `make demo` and `make dev` run the page with live reload. After a change of the dependencies, run
`make licenses` and commit the result. A few rules that are not up for discussion:

- **The router comes first.** Everything in the feeder has a limit and drops rather than waits. It only reads.
- **Privacy is enforced twice,** in the feeder and in the server. No single connections, no destinations of people's devices, no DNS questions.
- **Nothing about the home is asked outside.** Lists are fetched as a whole.
- **Only invented addresses** in code, tests and documents, from the ranges for documentation.

By sending a change you agree that it is published under the project's licence, the
[GNU Affero General Public License, version 3 only](LICENSE).
