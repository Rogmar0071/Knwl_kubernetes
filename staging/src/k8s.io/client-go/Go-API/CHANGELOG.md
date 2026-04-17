This file documents Go API changes in client-go.

Breaking API changes *must* be documented here, together with instructions on
how to deal with them or why they are expected to have no impact.

Go API changes are typically not included in the Kubernetes release notes, so
non-breaking noteworthy Go API changes *may* be documented here if they are
useful to know about for developers.

### Expose both Discovery interfaces in Discover() result

A lot of code calls Discover and passes the result on to other APIs or invokes
a method. Exposing the new WithContext interface in a union of the old and new
interfaces makes the new methods more discoverable (code completion, docs) and
simplifies the transition to the new methods (no need for casting).

The downside is that consumers which mock the Clientset interface may have to
extend their Discover implementation. Consumers which embed a Clientset and
only override other methods (a common pattern) are not affected.

```
- ./kubernetes.(*Clientset).Discovery: changed from func() k8s.io/client-go/discovery.DiscoveryInterface to func() k8s.io/client-go/discovery.DiscoveryInterfaces
- ./kubernetes/fake.(*Clientset).Discovery: changed from func() k8s.io/client-go/discovery.DiscoveryInterface to func() k8s.io/client-go/discovery.DiscoveryInterfaces
- ./kubernetes.Interface.Discovery: changed from func() k8s.io/client-go/discovery.DiscoveryInterface to func() k8s.io/client-go/discovery.DiscoveryInterfaces
```

### KEP-5491: DRA: List Types for Attributes [Alpha] 

See [PR #137190](https://github.com/kubernetes/kubernetes/pull/137190).

```
- ./applyconfigurations/resource/v1beta1.DeviceAttributeApplyConfiguration: old is comparable, new is not
- ./applyconfigurations/resource/v1beta2.DeviceAttributeApplyConfiguration: old is comparable, new is not
- ./applyconfigurations/resource/v1.DeviceAttributeApplyConfiguration: old is comparable, new is not
```

### Add GC to client-go TLS cache

See [PR #136355](https://github.com/kubernetes/kubernetes/pull/136355).

```
- ./transport.DialerStopCh: removed
```

### Fix API serialization compatibility regression in VolumeMountStatus

See [PR #137836](https://github.com/kubernetes/kubernetes/pull/137836).

```
- ./applyconfigurations/core/v1.VolumeMountStatusApplyConfiguration.Image: removed
- ./applyconfigurations/core/v1.VolumeMountStatusApplyConfiguration.VolumeStatusApplyConfiguration: removed
- ./applyconfigurations/core/v1.(*VolumeMountStatusApplyConfiguration).WithImage: removed
```

### DRA device taints: graduate to beta

See [PR #137170](https://github.com/kubernetes/kubernetes/pull/137170).

```
- ./informers/resource/v1beta2.Interface.DeviceTaintRules: added
- ./kubernetes/typed/resource/v1beta2.DeviceTaintRulesGetter.DeviceTaintRules: added
```

### Add metric tracking the latest cached rv of informers

See [PR #137419](https://github.com/kubernetes/kubernetes/pull/137419).

```
- ./tools/cache.FIFOMetricsProvider: removed
- ./tools/cache.InformerMetricsProvider.NewStoreResourceVersionMetric: added
- ./tools/cache.InformerOptions.FIFOMetricsProvider: removed
- ./tools/cache.NewIndexer: changed from func(KeyFunc, Indexers) Indexer to func(KeyFunc, Indexers, ...StoreOption) Indexer
- ./tools/cache.NewThreadSafeStore: changed from func(Indexers, Indices) ThreadSafeStore to func(Indexers, Indices, ...ThreadSafeStoreOption) ThreadSafeStore
- ./tools/cache.SetFIFOMetricsProvider: removed
- ./tools/cache.SharedIndexInformerOptions.FIFOMetricsProvider: removed
```

### Rename `name` to `command` in kuberc credentialPluginAllowlist entries

See [PR #137272](https://github.com/kubernetes/kubernetes/pull/137272).

```
- ./tools/clientcmd/api.AllowlistEntry.Name: removed
```

### Add Resource Version query and Bookmarks to thread safe store

See [PR #134827](https://github.com/kubernetes/kubernetes/pull/134827).

```
- ./tools/cache.Store.Bookmark: added
- ./tools/cache.Store.LastStoreSyncResourceVersion: added
- ./tools/cache.ThreadSafeStore.Bookmark: added
- ./tools/cache.ThreadSafeStore.DeleteWithObject: added
- ./tools/cache.ThreadSafeStore.LastStoreSyncResourceVersion: added
```

### apimachinery + client-go + device taint eviction unit test: context-aware Start/WaitFor, waiting through channels

See [PR #135395](https://github.com/kubernetes/kubernetes/pull/135395).

```
- ./informers.SharedInformerFactory.StartWithContext: added
- ./informers.SharedInformerFactory.WaitForCacheSyncWithContext: added
- ./tools/cache.Controller.HasSyncedChecker: added
- ./tools/cache.Queue.HasSyncedChecker: added
- ./tools/cache.ResourceEventHandlerRegistration.HasSyncedChecker: added
- ./tools/cache.SharedInformer.HasSyncedChecker: added
- ./tools/cache/synctrack.AsyncTracker.UpstreamHasSynced: removed
- ./tools/cache/synctrack.SingleFileTracker.UpstreamHasSynced: removed
```

### Add identifier-based queue depth metrics for RealFIFO

See [PR #135782](https://github.com/kubernetes/kubernetes/pull/135782).

```
- ./informers/internalinterfaces.SharedInformerFactory.InformerName: added
- ./informers/internalinterfaces.SharedInformerFactory.InformerName: added
```

### Ensure that processing does not block queue writers in RealFIFO

See [PR #136264](https://github.com/kubernetes/kubernetes/pull/136264).

```
- ./tools/cache.Pop: removed
```

### Add atomic replace in client-go

See [PR #135462](https://github.com/kubernetes/kubernetes/pull/135462).

```
- ./tools/cache.QueueWithBatch.PopBatch: changed from func(ProcessBatchFunc) error to func(ProcessBatchFunc, PopProcessFunc) error
- ./tools/cache.(*RealFIFO).PopBatch: changed from func(ProcessBatchFunc) error to func(ProcessBatchFunc, PopProcessFunc) error
```

### Drop autoscaling v2beta1 and v2beta2

See [PR #135615](https://github.com/kubernetes/kubernetes/pull/135615).

```
- ./informers/autoscaling.Interface.V2beta1: removed
- ./informers/autoscaling.Interface.V2beta2: removed
- ./kubernetes.(*Clientset).AutoscalingV2beta1: removed
- ./kubernetes.(*Clientset).AutoscalingV2beta2: removed
- ./kubernetes/fake.(*Clientset).AutoscalingV2beta1: removed
- ./kubernetes/fake.(*Clientset).AutoscalingV2beta2: removed
- ./kubernetes.Interface.AutoscalingV2beta1: removed
- ./kubernetes.Interface.AutoscalingV2beta2: removed
- package k8s.io/client-go/applyconfigurations/autoscaling/v2beta1: removed
- package k8s.io/client-go/applyconfigurations/autoscaling/v2beta2: removed
- package k8s.io/client-go/informers/autoscaling/v2beta1: removed
- package k8s.io/client-go/informers/autoscaling/v2beta2: removed
- package k8s.io/client-go/kubernetes/typed/autoscaling/v2beta1/fake: removed
- package k8s.io/client-go/kubernetes/typed/autoscaling/v2beta1: removed
- package k8s.io/client-go/kubernetes/typed/autoscaling/v2beta2/fake: removed
- package k8s.io/client-go/kubernetes/typed/autoscaling/v2beta2: removed
- package k8s.io/client-go/listers/autoscaling/v2beta1: removed
- package k8s.io/client-go/listers/autoscaling/v2beta2: removed
```

### Changes before Kubernetes 1.36

For older changes refer to the commit messages and PR descriptions.
