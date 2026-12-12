# Build and verify a CMS binary from a tag

Use Go 1.26 or later. To compare results between machines, record the exact
Go version and target platform; a Linux binary will not match a Windows
binary, and another Go release can produce different bytes.

These commands use a POSIX shell. Set `CMS_TAG` to the actual upstream tag
you want to build. A tag name in this guide is not a promise that it exists.

```sh
: "${CMS_TAG:?Set CMS_TAG to the upstream Git tag to build}"
work=$(mktemp -d)
git clone https://github.com/HoangNam18/hnam-cms-go.git "$work/source"
cd "$work/source"
git switch --detach "refs/tags/$CMS_TAG"
git rev-parse HEAD
test -z "$(git status --porcelain)"
go version
go env GOOS GOARCH
go mod verify
mkdir -p "$work/artifacts"
go build -mod=readonly -trimpath -buildvcs=true \
  -o "$work/artifacts/cms" ./cmd/cms
go version -m "$work/artifacts/cms"
```

Keep the artifact outside the source tree so writing the binary does not
dirty the checkout. The package built is `hnamcms/cmd/cms`. In the binary's
build information, compare `vcs.revision` with `git rev-parse HEAD` and check
`vcs.modified=false`. On Windows, use a `cms.exe` output name.

## Check the artifact after copying it

On systems with GNU coreutils:

```sh
cd "$work/artifacts"
sha256sum cms > cms.sha256
sha256sum -c cms.sha256
```

On macOS, use `shasum -a 256 cms > cms.sha256` and
`shasum -a 256 -c cms.sha256`. Store the checksum alongside the binary, and
verify it again after transferring both files. For a Windows build, substitute
`cms.exe` for `cms` in the checksum commands.

A matching checksum proves that the bytes match the saved checksum.
It does not establish who published a binary; to verify an artifact from
someone else, obtain the expected checksum through a trusted channel.
