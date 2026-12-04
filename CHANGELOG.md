# Changelog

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
