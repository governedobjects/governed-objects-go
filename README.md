# governed-objects-go

Governed Objects is a policy-aware primitive for organizational assets: every
object has a declarative type, a canonical state, and an accepted-history
log, and every create/read/action goes through an explicit capability check
before it is accepted. This module (`governed-objects-go`) is the Go
reference runtime. See the
[specification](https://github.com/governedobjects/governed-objects-spec) and
the [conformance suite](https://github.com/governedobjects/governed-objects-conformance)
for the normative rules this runtime implements and tests against.

## Status

Experimental, version 0.3.0, `0.x`. This is not a production, formal
conformance, interoperability or security claim, and there is no implied
feature parity with the Python runtime. It targets specification revision
`draft2.2` and self-reports 74/2/2/0 (pass/not applicable/not executable/
fail) against the published conformance suite 0.3.0, Core scope for that
revision; see the conformance adapter below to reproduce that result
yourself. The suite's own claim text for that run:

> Implementation "governed-objects-go" version "0.3.0" passes the Governed
> Objects Conformance Suite 0.3.0 for v0alpha1 draft2.2 Core (self-attested;
> not certified). Not executed by suite 0.3.0: D22-CON-001, D22-CS4-003.
> Conditional capabilities claimed: governance_reconfiguration,
> mutable_objects, relationship_add, relationship_remove, replay, restart,
> restoration, semantic_portability_view, type_version_exposed,
> unconditional_mutation.

The `restart` capability covers exactly this: the adapter rebuilds the runtime
in-process over the surviving in-memory store. It does not show process or disk
durability.

## Install

```sh
go get github.com/governedobjects/governed-objects-go@v0.3.0
```

```go
import (
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/runtime"
)
```

The module version is `version.Version` in the `version` package. The module
declares Go 1.23 and uses only the standard library and local packages.

## Example

Defining a type, creating an actor and an object, and performing one accepted
and one denied operation:

```go
package main

import (
	"fmt"

	"github.com/governedobjects/governed-objects-go/auth"
	"github.com/governedobjects/governed-objects-go/core"
	"github.com/governedobjects/governed-objects-go/runtime"
	"github.com/governedobjects/governed-objects-go/store"
	"github.com/governedobjects/governed-objects-go/types"
)

func main() {
	s := store.NewMemoryStore()
	r := runtime.NewRuntime(s, auth.NewGrantAuthorizer(map[core.Actor]auth.Grants{
		"writer": {ByType: map[core.TypeIdentity][]auth.Capability{
			"example.widget": {auth.CapCreate, auth.CapRead},
		}},
	}))

	widget := types.PortableType{
		Identity: "example.widget",
		Version:  "1",
		Fields:   map[string]types.FieldKind{"label": types.FieldString},
	}
	if err := r.RegisterPortableType(widget); err != nil {
		panic(err)
	}

	out, obj := r.CreateObject(
		core.OperationContext{Actor: "writer", Action: core.ActionCreate},
		"w-1", widget.Binding(), map[string]string{"label": "first"},
	)
	fmt.Println("accepted create:", out.Kind, obj.ObjectVersion)
	// accepted create: accepted 1

	out, obj = r.CreateObject(
		core.OperationContext{Actor: "stranger", Action: core.ActionCreate},
		"w-2", widget.Binding(), map[string]string{"label": "second"},
	)
	fmt.Println("denied create:", out.Kind, obj)
	// denied create: denied <nil>
}
```

`NewGrantAuthorizer` denies every actor not listed; there is no built-in
default grant. Capabilities listed under `ByType` apply to that Type Identity
only. Granting across every type is written explicitly as `AllTypes`, which is
also the only way to grant a request that names no type, such as import.

An accepted mutation returns the object record only to an actor that may read
it; other actors receive the outcome, with the Object Version, and a nil record.
A type with a lifecycle creates objects in `InitialState`, or in the first of
`LifecycleStates` when that is empty. A non-empty `RelationshipTypes` list
limits which relationship types can be added.

## Import limits and closed bundles

`Runtime.ImportBundle` refuses a bundle over any of these limits as
`IMPORT_LIMIT_EXCEEDED`, naming the limit, and restores none of it.

| `runtime.ImportLimits` field | Default | Counts |
| --- | --- | --- |
| `MaxObjects` | 10,000 | objects in a bundle |
| `MaxEventsPerObject` | 100,000 | history entries of one object |
| `MaxRelationshipEntriesPerObject` | 200,000 | one object's current relationships, creation baseline relationships and relationship history entries together |
| `MaxBundleBytes` | 32 MiB | artifact text length; for an `ImportBundle`, the length of every string in it plus one per object, history entry, relationship triple and state field |
| `MaxArtifactValues` | 2,000,000 | JSON values in artifact text: objects, lists, strings, numbers, `true`, `false` and `null`, not member names |
| `MaxArtifactContainers` | 500,000 | objects and lists together in artifact text |
| `MaxArtifactDepth` | 64 | nesting of objects and lists in artifact text |

Set them with `Runtime.SetImportLimits`; a field of zero or less keeps its
default. The last three apply only to artifact text, and `MaxBundleBytes`
applies to it too. `interchange.DecodeArtifact` checks all four at their
defaults before it builds anything from the text. To apply the receiving
runtime's limits instead, call
`interchange.DecodeArtifactWithin(data, rt.ImportLimits())`.

Objects with long histories may need higher limits than the defaults, usually
`MaxBundleBytes` first.

Artifact text that is not valid UTF-8, or that escapes half of a surrogate pair,
is refused as `MALFORMED_ARTIFACT`; it is never repaired.

**Authorize the uploader before decoding untrusted artifacts.** Decoding takes
no actor and checks no authority: only `ImportBundle` does, after the decoding
has been paid for.

`interchange.Export` with `Closed` set is refused as `BUNDLE_CLOSURE_VIOLATED`
unless every target of the selected objects' current relationships is also
selected. Targets that appear only in history are not required.

## Text

Stored content is Unicode text. A write whose strings are not (invalid UTF-8,
including an encoded surrogate) is refused: native operations as invalid,
`ImportBundle` as `MALFORMED_ARTIFACT`, and type registration with an error.
`interchange.Export` refuses to export such a string already in a store, as
`UNSUPPORTED_SEMANTIC_FEATURE`, rather than let encoding replace it. A change to
another field of an object whose stored state holds one is refused too; replace
that field to continue. The refusal applies only to what the runtime stores: a
host that serializes records it has read should check them itself.

## Running the tests and the conformance adapter

With a Go 1.23+ toolchain:

```sh
go test ./...
go vet ./...
```

No toolchain download, workspace configuration or new external dependency is
required. The conformance adapter under `conformance-adapter/` is a separate
module that builds against this module through a local `replace`; it speaks
the suite's adapter protocol on stdin/stdout. The runner is in the
[`governed-objects-conformance`](https://github.com/governedobjects/governed-objects-conformance)
repository. Run these commands from the root of that repository, with the
adapter path pointing into this checkout:

```sh
python -m runner --adapter-command "path/to/governed-objects-go/conformance-adapter/launch.sh" --output-dir results-go
python -m runner --verify-bundle results-go
```

Set `CONFORMANCE_GO_BIN` to a directory containing a `go` binary if none is
on `PATH`.

Tested on Linux. macOS is expected to work but is untested. On Windows, use
WSL. The adapters are `bash` scripts.

## Known limits

- Experimental, `0.x`: no production, conformance-certification,
  interoperability or security claim, and no feature parity with the Python
  runtime.
- `RegisterType` requires all five `Behavior` functions (`ValidateState`,
  `ValidateCreate`, `ValidateUpdate`, `ValidateTransition`, `Reduce`);
  `RegisterPortableType` is a schema-only shortcut over the same mechanism
  for flat string/decimal-string fields and declared lifecycle transitions.
  Only one registered version per type identity is supported.
- `interchange` and the runtime import/PRC paths are a provisional,
  representation-limited, non-normative experiment (artifact revisions
  `go-core-interchange-experiment/1` and `/2`), not an official wire
  standard. Import is privileged new-target restoration, staged and atomic;
  it is not ordinary replay.
- Export does not apply import limits. An object whose history has grown past
  the receiving runtime's limits exports, and is refused there until the
  receiver raises them.
- Decoding an artifact within the limits can still use many times its size in
  memory. The most found at the default limits was about 460 MiB, some 14 times
  `MaxBundleBytes`, and about 3 seconds, in one set of measurements. Relative to
  its own size a small text of tiny objects costs more: 4 MB used about 220 MiB.
  The limits are per call: a host that decodes untrusted artifacts
  should lower them to what it expects and bound how many it decodes at once.
- An object imported with an Object Version at or near the largest the runtime
  holds (int64) accepts few or no further changes; they are refused as
  `OBJECT_VERSION_SPACE_EXHAUSTED`.
- Hooks/Authorizer code, audit sinks and direct `store`/`Inspect`/
  `ResolveType`/`SetGovernance`/`SetImportLimits`/`SetAuditSink`/
  `AuditRecords` access are
  trusted integration surfaces, not authenticated endpoints; hooks must be pure
  and must not reenter the `Runtime`. A `Runtime` serializes its own calls;
  multiple runtimes or external concurrent store mutation are outside that
  guarantee.
- Query/traversal/application/delegation/provider/agent features present in
  the Python runtime are not available here.

## License

This runtime is licensed under Apache 2.0; see `LICENSE`. `LICENSING.md`
explains the license model, and `NOTICE` carries attribution and trademark notes.
Contribution terms are in [CONTRIBUTING.md](CONTRIBUTING.md). Report security
issues as described in [SECURITY.md](SECURITY.md).
