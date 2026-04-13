This file documents Go API changes in apimachinery.

Breaking API changes *must* be documented here, together with instructions on
how to deal with them or why they are expected to have no impact.

Go API changes are typically not included in the Kubernetes release notes, so
non-breaking noteworthy Go API changes *may* be documented here if they are
useful to know about for developers.

### Revert DV native error matcher and errors

See [PR #137017](https://github.com/kubernetes/kubernetes/pull/137017).

```
- ./pkg/util/validation/field.Error.DeclarativeNative: removed
- ./pkg/util/validation/field.ErrorList.MarkDeclarativeNative: removed
- ./pkg/util/validation/field.(*Error).MarkDeclarativeNative: removed
- ./pkg/util/validation/field.ErrorMatcher.ByDeclarativeNative: removed
```

### KEP-4671: Add Declarative Validation to Workload API

See [PR #135164](https://github.com/kubernetes/kubernetes/pull/135164).

```
- ./pkg/api/validation/path.NameMayNotBe: removed
- ./pkg/api/validation/path.NameMayNotContain: removed
```

### Changes before Kubernetes 1.36

For older changes refer to the commit messages and PR descriptions.
