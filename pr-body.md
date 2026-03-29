#### What type of PR is this?

/kind feature
/kind api-change

#### What this PR does / why we need it:

This PR implements the preservation of UDP flows for terminating endpoints that are still processing existing connections.
It adds a new field `Processing` to `EndpointConditions` in the EndpointSlice API (v1 and v1beta1).
Kube-proxy is updated to respect this field during UDP conntrack cleanup, ensuring that UDP flows are not prematurely cleared for endpoints that are in the process of terminating but still have active traffic.

#### Which issue(s) this PR is related to:

Fixes #134194

#### Special notes for your reviewer:

This implementation is based on the functional requirements of PR 54896.
It includes:
- API changes in `staging/src/k8s.io/api/discovery` (v1 and v1beta1).
- Internal type and conversion updates in `pkg/apis/discovery`.
- `kube-proxy` logic updates in `pkg/proxy/endpointslicecache.go` and `pkg/proxy/conntrack/cleanup.go`.
- Comprehensive test coverage in `pkg/proxy/conntrack/cleanup_test.go`.

#### Does this PR introduce a user-facing change?

```release-note
kube-proxy: preserve UDP flows for terminating endpoints that are still processing by adding a new `Processing` field to `EndpointConditions` in the EndpointSlice API.
```

#### Additional documentation e.g., KEPs (Kubernetes Enhancement Proposals), usage docs, etc.:

N/A
