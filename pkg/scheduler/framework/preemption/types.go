/*
Copyright The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package preemption

import (
	"errors"
	"sync/atomic"

	v1 "k8s.io/api/core/v1"
	schedulingapi "k8s.io/api/scheduling/v1alpha2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	schedulinglisters "k8s.io/client-go/listers/scheduling/v1alpha2"
	corev1helpers "k8s.io/component-helpers/scheduling/corev1"
	extenderv1 "k8s.io/kube-scheduler/extender/v1"
	fwk "k8s.io/kube-scheduler/framework"
	"k8s.io/kubernetes/pkg/scheduler/framework"

	"k8s.io/kubernetes/pkg/scheduler/util"
)

type podGroupPreemptor struct {
	priority         int32
	pods             []*v1.Pod
	podGroup         *schedulingapi.PodGroup
	preemptionPolicy v1.PreemptionPolicy
}

func newPodGroupPreemptor(pg *schedulingapi.PodGroup, pods []*v1.Pod) *podGroupPreemptor {
	preemptionPolicy := v1.PreemptLowerPriority
	for _, pod := range pods {
		if p := pod.Spec.PreemptionPolicy; p != nil && *p == v1.PreemptNever {
			preemptionPolicy = *p
		}
	}
	return &podGroupPreemptor{
		priority:         util.PodGroupPriority(pg),
		pods:             pods,
		podGroup:         pg,
		preemptionPolicy: preemptionPolicy,
	}
}

// Priority returns the scheduling priority of the preemptor.
// This value is used to identify potential victims (which must have lower priority).
func (p *podGroupPreemptor) Priority() int32 {
	return p.priority
}

// Members returns the list of Pods that belong to this preemptor.
func (p *podGroupPreemptor) Members() []*v1.Pod {
	return p.pods
}

// PodGroup returns a pod group connected with this preemptor.
func (p *podGroupPreemptor) PodGroup() *schedulingapi.PodGroup {
	return p.podGroup
}

// PreemptionPolicy returns a preemption policy of this preemptor.
func (p *podGroupPreemptor) PreemptionPolicy() v1.PreemptionPolicy {
	return p.preemptionPolicy
}

// Preemptor abstracts the entity that initiates preemption.
// It acts as a unified interface for single Pod or a PodGroup cases,
// allowing the preemption logic to treat them polymorphically.
type Preemptor interface {
	// Priority returns the scheduling priority of the preemptor.
	// This value is used to identify potential victims (which must have lower priority).
	Priority() int32

	// Members returns the list of Pods that belong to this preemptor.
	// For a single Pod preemptor, this returns a slice containing only that Pod.
	// For a PodGroup, this returns all Pods in the group.
	Members() []*v1.Pod
}

// Domain represents the boundary or scope within which the preemption logic is evaluated.
// It abstracts the scheduling domain, which can range from a single Node (for standard Pod preemption)
// to a group of Nodes or the entire Cluster (for PodGroup preemption).
type Domain interface {
	// Nodes returns a list of NodeInfo objects that belong to this domain.
	// The preemption logic uses this to check feasibility and resource availability
	// within the specific scope.
	Nodes() []fwk.NodeInfo

	// GetAllPossibleVictims returns all potential victims running within this domain (individual Pods or PodGroups).
	GetAllPossibleVictims() []DomainVictim

	// GetName returns a unique identifier for the domain.
	// This is primarily used for logging and debugging purposes.
	GetName() string
}

// domain represents the boundary or scope within which the preemption logic is evaluated.
type domain struct {
	nodes              []fwk.NodeInfo
	name               string
	allPossibleVictims []DomainVictim
}

// isPodGroupPreemptiblePod checks if a pod is a part of a pod group that should
// be treated as a single unit for preemption purposes.
// If the pod is a part of such a pod group, it returns the pod group and true.
// In all other cases, it returns nil and false.
func isPodGroupPreemptiblePod(p *v1.Pod, pgLister schedulinglisters.PodGroupLister) (*schedulingapi.PodGroup, bool) {
	if p.Spec.SchedulingGroup == nil {
		return nil, false
	}
	pgName := p.Spec.SchedulingGroup.PodGroupName
	pg, err := pgLister.PodGroups(p.Namespace).Get(*pgName)
	if err != nil {
		return nil, false
	}
	if mode := pg.Spec.DisruptionMode; mode == nil || *mode != schedulingapi.DisruptionModePodGroup {
		return nil, false
	}
	return pg, true
}

// newDomainForWorkloadPreemption creates a new domain for workload preemption.
// The domain is the whole cluster and it contains victims that are computed based
// on the pods and their scheduling groups.
// Pods that are part of a pod group with the PodGroup disruption mode are grouped
// together into a single victim. Otherwise, they are treated as individual victims.
func newDomainForWorkloadPreemption(snapshot fwk.SharedLister, pgLister schedulinglisters.PodGroupLister, nodes []fwk.NodeInfo, name string) (Domain, error) {
	podGroupStates := snapshot.PodGroupStates()

	var allPossibleVictims []DomainVictim
	processedPodGroups := make(map[string]bool)
	for _, node := range nodes {
		for _, podInfo := range node.GetPods() {
			p := podInfo.GetPod()
			if p.Spec.SchedulingGroup == nil || p.Spec.SchedulingGroup.PodGroupName == nil {
				v, err := newDomainVictim(snapshot, []fwk.PodInfo{podInfo}, corev1helpers.PodPriority(p))
				if err != nil {
					return nil, err
				}
				allPossibleVictims = append(allPossibleVictims, v)
			} else {
				pgName := *p.Spec.SchedulingGroup.PodGroupName
				if processedPodGroups[pgName] {
					continue
				}
				pg, err := pgLister.PodGroups(p.GetNamespace()).Get(pgName)
				isPodGroupMode := err == nil && pg.Spec.DisruptionMode != nil && *pg.Spec.DisruptionMode == schedulingapi.DisruptionModePodGroup
				if isPodGroupMode {
					processedPodGroups[pgName] = true
					pgState, err := podGroupStates.Get(p.GetNamespace(), pgName)
					if err != nil {
						return nil, err
					}
					pods := pgState.ScheduledPods()
					podInfos := make([]fwk.PodInfo, len(pods))
					for i, p := range pods {
						podInfos[i], _ = framework.NewPodInfo(p)
					}
					v, err := newDomainVictim(snapshot, podInfos, util.PodGroupPriority(pg))
					if err != nil {
						return nil, err
					}
					allPossibleVictims = append(allPossibleVictims, v)
				} else {
					v, err := newDomainVictim(snapshot, []fwk.PodInfo{podInfo}, corev1helpers.PodPriority(p))
					if err != nil {
						return nil, err
					}
					allPossibleVictims = append(allPossibleVictims, v)
				}
			}
		}
	}

	return &domain{
		nodes:              nodes,
		allPossibleVictims: allPossibleVictims,
		name:               name,
	}, nil
}

// NewDomainForPodByPodPreemption creates a new Domain specific to standard Pod-by-Pod preemption.
// It initializes the domain with a single node and creates a separate Victim for each Pod
// currently running on that node.
func NewDomainForPodByPodPreemption(snapshot fwk.SharedLister, node fwk.NodeInfo, name string) (Domain, error) {
	podGroupStates := snapshot.PodGroupStates()

	var allPossibleVictims []DomainVictim
	processedPodGroups := make(map[string]bool)
	for _, podInfo := range node.GetPods() {
		p := podInfo.GetPod()
		if p.Spec.SchedulingGroup == nil || p.Spec.SchedulingGroup.PodGroupName == nil {
			v, err := newDomainVictim(snapshot, []fwk.PodInfo{podInfo}, corev1helpers.PodPriority(p))
			if err != nil {
				return nil, err
			}
			allPossibleVictims = append(allPossibleVictims, v)
		} else {
			pgName := *p.Spec.SchedulingGroup.PodGroupName
			if processedPodGroups[pgName] {
				continue
			}
			processedPodGroups[pgName] = true

			pgState, err := podGroupStates.Get(p.GetNamespace(), pgName)
			if err != nil {
				return nil, err
			}

			pods := pgState.ScheduledPods()
			podInfos := make([]fwk.PodInfo, len(pods))
			for i, p := range pods {
				podInfos[i], _ = framework.NewPodInfo(p)
			}
			v, err := newDomainVictim(snapshot, podInfos, corev1helpers.PodPriority(podInfo.GetPod()))
			if err != nil {
				return nil, err
			}
			allPossibleVictims = append(allPossibleVictims, v)
		}
	}

	return &domain{
		nodes:              []fwk.NodeInfo{node.Snapshot()},
		allPossibleVictims: allPossibleVictims,
		name:               name,
	}, nil
}

// Nodes returns a list of NodeInfo objects that belong to this domain.
func (d *domain) Nodes() []fwk.NodeInfo {
	return d.nodes
}

func (d *domain) GetAllPossibleVictims() []DomainVictim {
	return d.allPossibleVictims
}

// GetName returns a unique identifier for the domain.
// This is primarily used for logging and debugging purposes.
func (d *domain) GetName() string {
	return d.name
}

// victim represents an atomic entity that can be preempted (a victim).
// It abstracts individual Pods and PodGroup, ensuring that
// atomic entities are treated as a single unit during eviction.
type Victim interface {
	// Priority returns the priority of the preemption unit.
	// For a single Pod, this is the Pod's priority.
	// For a PodGroup, this is the priority of the PodGroup.
	Priority() int32

	// Pods returns the list of all Pods that belong to this preemption unit.
	// Evicting this unit implies evicting all Pods in this list.
	Pods() []fwk.PodInfo

	// EarliestStartTime returns the earliest start time of all Pods in this preemption unit.
	EarliestStartTime() *metav1.Time

	// IsPodGroup returns true if the preemption unit represents a PodGroup.
	IsPodGroup() bool
}

// DomainVictim extends Victim to include information about the nodes affected by its eviction.
// It represents a preemption unit within a specific scheduling domain and allows
// the preemption logic to understand the blast radius of the eviction across multiple nodes.
type DomainVictim interface {
	Victim
	// AffectedNodes returns a map of Node names to NodeInfo for all nodes
	// where members of this preemption unit are currently running.
	// This allows the preemption logic to identify the blast radius of evicting this unit.
	AffectedNodes() map[string]fwk.NodeInfo
}

type victim struct {
	pods              []fwk.PodInfo
	priority          int32
	earliestStartTime *metav1.Time
}

// Pods returns the list of all Pods that belong to this preemption unit.
// Evicting this unit implies evicting all Pods in this list.
var _ Victim = &victim{}

func (v *victim) Pods() []fwk.PodInfo {
	return v.pods
}

// Priority returns the priority of the preemption unit.
// For a single Pod, this is the Pod's priority.
// For a PodGroup, this is the priority of the PodGroup.
func (v *victim) Priority() int32 {
	return v.priority
}

// EarliestStartTime returns the earliest start time of all Pods in this victim.
func (v *victim) EarliestStartTime() *metav1.Time {
	return v.earliestStartTime
}

// IsPodGroup returns true if the preemption unit represents a PodGroup.
func (v *victim) IsPodGroup() bool {
	return v.pods[0].GetPod().Spec.SchedulingGroup != nil && v.pods[0].GetPod().Spec.SchedulingGroup.PodGroupName != nil
}

// NewVictim creates a new Victim representing a set of Pods (or a PodGroup) that can be preempted together.
// It calculates the earliest start time among all provided Pods
func NewVictim(pods []fwk.PodInfo, priority int32) Victim {
	var earliest *metav1.Time
	for _, pInfo := range pods {
		t := util.GetPodStartTime(pInfo.GetPod())
		if earliest == nil || (t != nil && t.Before(earliest)) {
			earliest = t
		}
	}

	return &victim{
		priority:          priority,
		pods:              pods,
		earliestStartTime: earliest,
	}
}

// domainVictim is the default implementation of the DomainVictim interface,
// wrapping a Victim and explicitly maintaining the set of affected nodes.
type domainVictim struct {
	Victim
	affectedNodes map[string]fwk.NodeInfo
}

func (dv *domainVictim) AffectedNodes() map[string]fwk.NodeInfo {
	return dv.affectedNodes
}

var _ DomainVictim = &domainVictim{}

// newDomainVictim creates a DomainVictim from the given pods and priority.
// It retrieves the NodeInfo for each pod from the snapshot and stores its copy
// in the affectedNodes map to represent the nodes affected by evicting these pods.
func newDomainVictim(snapshot fwk.SharedLister, pods []fwk.PodInfo, priority int32) (DomainVictim, error) {
	nodeSnapshot := snapshot.NodeInfos()
	nodes := make(map[string]fwk.NodeInfo)
	for _, pInfo := range pods {
		nodeName := pInfo.GetPod().Spec.NodeName
		nodeInfo, err := nodeSnapshot.Get(nodeName)
		if err != nil {
			return nil, errors.New("failed to get node info from snapshot")
		}
		nodes[nodeName] = nodeInfo.Snapshot()
	}

	return &domainVictim{
		Victim:        NewVictim(pods, priority),
		affectedNodes: nodes,
	}, nil
}

// Candidate represents a nominated node on which the preemptor can be scheduled,
// along with the list of victims that should be evicted for the preemptor to fit the node.
type Candidate interface {
	// Victims wraps a list of to-be-preempted Pods and the number of PDB violation.
	Victims() *extenderv1.Victims
	// Name returns the target domain(for pod group)/node name where the preemptor gets nominated to run.
	Name() string
}

type candidate struct {
	victims *extenderv1.Victims
	name    string
}

// Victims returns s.victims.
func (s *candidate) Victims() *extenderv1.Victims {
	return s.victims
}

// Name returns s.name.
func (s *candidate) Name() string {
	return s.name
}

type candidateList struct {
	idx   int32
	items []Candidate
}

// newCandidateList creates a new candidate list with the given capacity.
func newCandidateList(capacity int32) *candidateList {
	return &candidateList{idx: -1, items: make([]Candidate, capacity)}
}

// add adds a new candidate to the internal array atomically.
// Note: in case the list has reached its capacity, the candidate is disregarded
// and not added to the internal array.
func (cl *candidateList) add(c *candidate) {
	if idx := atomic.AddInt32(&cl.idx, 1); idx < int32(len(cl.items)) {
		cl.items[idx] = c
	}
}

// size returns the number of candidate stored. Note that some add() operations
// might still be executing when this is called, so care must be taken to
// ensure that all add() operations complete before accessing the elements of
// the list.
func (cl *candidateList) size() int32 {
	return min(atomic.LoadInt32(&cl.idx)+1, int32(len(cl.items)))
}

// get returns the internal candidate array. This function is NOT atomic and
// assumes that all add() operations have been completed.
func (cl *candidateList) get() []Candidate {
	return cl.items[:cl.size()]
}
