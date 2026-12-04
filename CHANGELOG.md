# Changelog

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
