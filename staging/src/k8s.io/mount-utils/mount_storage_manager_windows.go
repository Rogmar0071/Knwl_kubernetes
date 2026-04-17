//go:build windows
// +build windows

/*
Copyright 2025 The Kubernetes Authors.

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

package mount

import (
	"fmt"

	"k8s.io/klog/v2"
	"k8s.io/mount-utils/pkg/cim"
)

type SMBManager struct {
}

// do the SMB mount with username, password, remotepath
func (mgr SMBManager) NewSMBMapping(username, password, remotePath string) error {
	if username == "" || password == "" || remotePath == "" {
		return fmt.Errorf("invalid parameter(username: %s, password: %s, remotepath: %s)", username, sensitiveOptionsRemoved, remotePath)
	}

	return cim.WithCOMThread(func() error {
		result, err := cim.NewSmbGlobalMapping(remotePath, username, password, true)
		if err != nil {
			return fmt.Errorf("NewSmbGlobalMapping failed. result: %d, err: %v", result, err)
		}
		return nil
	})
}

// check whether remotePath is already mounted
func (mgr SMBManager) IsSMBMappingExist(remotePath string) (bool, error) {
	var isMapped bool
	err := cim.WithCOMThread(func() error {
		inst, err := cim.QuerySmbGlobalMappingByRemotePath(remotePath)
		if err != nil {
			return err
		}

		status, err := cim.GetSmbGlobalMappingStatus(inst)
		if err != nil {
			return err
		}

		isMapped = status == cim.SmbMappingStatusOK
		return nil
	})
	return isMapped, cim.IgnoreNotFound(err)
}

// remove SMB mapping
func (mgr SMBManager) RemoveSMBMapping(remotePath string) error {
	return cim.WithCOMThread(func() error {
		err := cim.RemoveSmbGlobalMappingByRemotePath(remotePath)
		if err != nil {
			return fmt.Errorf("error remove smb mapping '%s'. err: %v", remotePath, err)
		}
		return nil
	})
}

type DefaultStorageManager struct {
}

func NewDefaultStorageManager() *DefaultStorageManager {
	return &DefaultStorageManager{}
}

func (mgr DefaultStorageManager) PartitionDisk(disk DiskIdentifier) error {
	initialized, err := mgr.IsDiskInitialized(disk)
	if err != nil {
		klog.Errorf("IsDiskInitialized failed: %v", err)
	}

	if !initialized {
		klog.V(4).Infof("Initializing disk %s", disk)
		err = mgr.InitializeDisk(disk)
		if err != nil {
			klog.Errorf("failed InitializeDisk %v", err)
			return err
		}
	} else {
		klog.V(4).Infof("Disk %s already initialized", disk)
	}

	klog.V(4).Infof("Checking if disk %s has basic partitions", disk)
	partitioned, err := mgr.BasicPartitionsExist(disk)
	if err != nil {
		klog.Errorf("failed check BasicPartitionsExist %v", err)
		return err
	}
	if !partitioned {
		klog.V(4).Infof("Creating basic partition on disk %s", disk)
		err = mgr.CreateBasicPartition(disk)
		if err != nil {
			klog.Errorf("failed CreateBasicPartition %v", err)
			return err
		}
	} else {
		klog.V(4).Infof("Disk %s already partitioned", disk)
	}
	return nil
}

func (mgr DefaultStorageManager) IsDiskInitialized(disk DiskIdentifier) (bool, error) {
	diskNumber, err := ValidateDiskNumber(disk)
	if err != nil {
		return false, err
	}

	var partitionStyle int32
	err = cim.WithCOMThread(func() error {
		disk, err := cim.QueryDiskByNumber(diskNumber, cim.DiskSelectorListForPartitionStyle)
		if err != nil {
			return fmt.Errorf("error checking initialized status of disk %d: %v", diskNumber, err)
		}

		partitionStyle, err = cim.GetDiskPartitionStyle(disk)
		if err != nil {
			return fmt.Errorf("failed to query partition style of disk %d: %v", diskNumber, err)
		}

		return nil
	})
	return partitionStyle != cim.PartitionStyleUnknown, err
}

func (mgr DefaultStorageManager) InitializeDisk(disk DiskIdentifier) error {
	diskNumber, err := ValidateDiskNumber(disk)
	if err != nil {
		return err
	}

	return cim.WithCOMThread(func() error {
		disk, err := cim.QueryDiskByNumber(diskNumber, nil)
		if err != nil {
			return fmt.Errorf("failed to initializing disk %d. error: %w", diskNumber, err)
		}

		result, err := cim.InitializeDisk(disk, cim.PartitionStyleGPT)
		if result != 0 || err != nil {
			return fmt.Errorf("failed to initializing disk %d: result %d, error: %w", diskNumber, result, err)
		}

		return nil
	})
}

func (mgr DefaultStorageManager) BasicPartitionsExist(disk DiskIdentifier) (bool, error) {
	diskNumber, err := ValidateDiskNumber(disk)
	if err != nil {
		return false, err
	}

	var exist bool
	err = cim.WithCOMThread(func() error {
		partitions, err := cim.ListPartitionsWithFilters(nil, cim.FilterForPartitionOnDisk(diskNumber), cim.FilterForPartitionsOfTypeNormal())
		if cim.IgnoreNotFound(err) != nil {
			return fmt.Errorf("error checking presence of partitions on disk %d:, %v", diskNumber, err)
		}

		exist = len(partitions) > 0
		return nil
	})
	return exist, err
}

func (mgr DefaultStorageManager) CreateBasicPartition(disk DiskIdentifier) error {
	diskNumber, err := ValidateDiskNumber(disk)
	if err != nil {
		return err
	}

	return cim.WithCOMThread(func() error {
		disk, err := cim.QueryDiskByNumber(diskNumber, nil)
		if err != nil {
			return err
		}

		result, err := cim.CreatePartition(
			disk,
			nil,                           // Size
			true,                          // UseMaximumSize
			nil,                           // Offset
			nil,                           // Alignment
			nil,                           // DriveLetter
			false,                         // AssignDriveLetter
			nil,                           // MbrType,
			cim.GPTPartitionTypeBasicData, // GPT Type
			false,                         // IsHidden
			false,                         // IsActive,
		)
		if (result != 0 && result != cim.ErrorCodeCreatePartitionAccessPathAlreadyInUse) || err != nil {
			return fmt.Errorf("error creating partition on disk %d. result: %d, err: %v", diskNumber, result, err)
		}

		result, _, err = cim.RefreshDisk(disk)
		if result != 0 || err != nil {
			return fmt.Errorf("error rescan disk (%d). result %d, error: %v", diskNumber, result, err)
		}

		partitions, err := cim.ListPartitionsWithFilters(nil, cim.FilterForPartitionOnDisk(diskNumber), cim.FilterForPartitionsOfTypeNormal())
		if err != nil {
			return fmt.Errorf("error query basic partition on disk %d:, %v", diskNumber, err)
		}

		if len(partitions) == 0 {
			return fmt.Errorf("failed to create basic partition on disk %d:, %v", diskNumber, err)
		}

		partition := partitions[0]
		result, status, err := cim.SetPartitionState(partition, true)
		if result != 0 || err != nil {
			return fmt.Errorf("error bring partition %v on disk %d online. result: %d, status %s, err: %v", partition, diskNumber, result, status, err)
		}

		return nil
	})
}

// ListVolumesOnDisk - returns back list of volumes(volumeIDs) in the disk (requested in diskID).
func (mgr DefaultStorageManager) ListVolumesOnDisk(disk DiskIdentifier) (volumeIDs []VolumeIdentifier, err error) {
	diskNumber, err := ValidateDiskNumber(disk)
	if err != nil {
		return
	}

	err = cim.WithCOMThread(func() error {
		partitions, err := cim.ListPartitionsOnDisk(diskNumber, 0, cim.PartitionSelectorListObjectID)
		if err != nil {
			return fmt.Errorf("failed to list partition on disk %d: %w", diskNumber, err)
		}

		volumes, err := cim.FindVolumesByPartition(partitions)
		if cim.IgnoreNotFound(err) != nil {
			return fmt.Errorf("failed to list volumes on disk %d: %w", diskNumber, err)
		}

		for _, volume := range volumes {
			uniqueID, err := cim.GetVolumeUniqueID(volume)
			if err != nil {
				return fmt.Errorf("failed to get unique ID for volume %v: %w", volume, err)
			}
			volumeIDs = append(volumeIDs, VolumeIdentifier(uniqueID))
		}

		return nil
	})
	return
}
