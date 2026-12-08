# Changelog

## 0.3.0 (2026-12-08)

Hardening release: enforcement points, read rules, restoration governance, transactions and resource limits, with property and fuzz testing.

### Security fixes

- Audit records returned with objects, and unbounded audit growth.
- Governance references of restored objects that were not rechecked.
- Exports that could mix revisions, or declare a bundle closed when it was not.
- Import, replay and artifact decoding whose cost was unbounded or grew faster than their input.
- Text that is not valid Unicode, accepted on writes or silently replaced.
- A lifecycle field declared without states.

Found through independent reviews using other AI models, and through property-based and fuzz testing.

### Behaviour changes

Audit:

- Audit records go to a bounded sink: by default each `Runtime` keeps the latest 1024, with details cut to 512 bytes. See `SetAuditSink` and `AuditRecords`.
- `Read`, mutation results and `Inspect` leave `ObjectRecord.AuditRecords` empty. The field is deprecated.

Restoration and export:

- The store marks restored objects. While a restored object's governance reference does not resolve under `SetGovernance`, reads, changes and export are denied. Objects created locally are not rechecked.
- Export reads every selected object at one instant (`ReadAll`).
- Export with `Closed` set is refused unless every current relationship target is selected.

Types:

- A lifecycle field with no states is refused at registration.
- `interchange.PortableTypeFromDefinition` is deprecated.

Import limits:

- Imports are refused as `IMPORT_LIMIT_EXCEEDED` over these defaults: 10,000 objects; 100,000 history entries per object; 200,000 relationship entries per object; 32 MiB per bundle.
- `DecodeArtifact` refuses text over 32 MiB, over 2,000,000 JSON values, over 500,000 objects and lists, or nested more than 64 deep.
- Hosts set limits with `SetImportLimits`. `DecodeArtifact` always uses the defaults; use `DecodeArtifactWithin(data, rt.ImportLimits())`.
- The limit check comes before the other bundle checks.

Text:

- Strings that are not valid UTF-8 are refused on every write, on import, in type definitions and on decode. Artifact text that escapes half of a surrogate pair is refused too.
- Export refuses rather than repairs such a value already stored.

### Upgrade notes

- Code that read `ObjectRecord.AuditRecords` gets no error, only nothing. Use `Runtime.AuditRecords` or supply a sink. A rebuilt runtime starts with no records unless the sink persists them.
- A runtime rebuilt over a store that holds restored objects must configure their governance references again.
- Bundles or artifacts that earlier versions accepted may now be refused for size, shape or text.
- Authorize the uploader before decoding untrusted artifacts. Decoding checks no authority.
- An object whose stored state holds invalid text refuses other changes until that field is replaced. If its history holds the value, it cannot be exported.
- A configured governance reference that is not valid text makes creation under it invalid.

### Known limits

- An object imported with an Object Version at or near the largest the runtime holds accepts few or no further changes.
- Decoding within the limits can still use many times the input's size in memory; see the README.

## 0.2.1 (2026-12-04)

Completes the security fixes in 0.2.0; an independent follow-up review found that several applied only to some entry points.

### Security fixes

- Initial state at creation, on import.
- Declared relationship types that were not enforced on import.

Found through independent reviews using other AI models, and by follow-up testing.

### Behaviour changes

- Import refuses history whose creation state is not the type's initial state, as `HISTORY_NOT_VALID_FOR_TYPE`.
- Import refuses relationship types outside a non-empty `RelationshipTypes` list, as `HISTORY_NOT_VALID_FOR_TYPE`, including relationships later removed.
- A creation-baseline relationship of an undeclared type now refuses with that code instead of `UNSUPPORTED_SEMANTIC_FEATURE`.
- New: `interchange.PortableTypeFromDefinitionWithInitialState` builds a definition that carries a declared initial lifecycle state.

### Upgrade notes

- Bundles that earlier versions accepted may now be refused, for example exports from 0.1.0, or from a source with a wider type definition or a different initial state. There is no migration path (`0.x`).
- `PortableTypeFromDefinition` is unchanged and still declares no initial state, so the first listed state applies. If a definition's initial state is another one, use `PortableTypeFromDefinitionWithInitialState`.

## 0.2.0 (2026-12-04)

### Security fixes

- Initial state at creation.
- Result content returned to callers without read authority.
- Grants for one object type that authorized other types.
- Declared relationship types that were not enforced.

Found through independent reviews using other AI models, and by follow-up testing.

### Behaviour changes

- Creation is limited to the initial state. The new `PortableType.InitialState` field names it and defaults to the first entry of `LifecycleStates`.
- `StaticAuthorizer` grants are per type. `NewGrantAuthorizer` takes `auth.Grants`, with capabilities listed per type in `ByType`; grants for every type are written explicitly in `AllTypes`. A request that names no type is covered only by `AllTypes`, and an unknown action is never allowed.
- Adding a relationship of an undeclared type is invalid when the object type declares a list of relationship types.
- An accepted command from a caller without read authority returns the outcome and Object Version with a nil record. Callers that use the record must check for nil. A caller with read authority receives what `Read` returns.
- Unkeyed `PortableType` composite literals no longer compile.
