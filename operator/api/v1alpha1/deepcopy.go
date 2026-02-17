/*
Copyright 2025.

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

package v1alpha1

import (
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Manual DeepCopy methods for nested types

// DeepCopyInto is a deepcopy function, copying the receiver, writing into out. in must be non-nil.
func (in *MariaDBRestoreSpec) DeepCopyInto(out *MariaDBRestoreSpec) {
	*out = *in
	out.MariaDB = in.MariaDB
	in.S3.DeepCopyInto(&out.S3)
	if in.Replication != nil {
		in, out := &in.Replication, &out.Replication
		*out = new(ReplicationConfig)
		(*in).DeepCopyInto(*out)
	}
	if in.StagingStorage != nil {
		in, out := &in.StagingStorage, &out.StagingStorage
		*out = new(StagingStorageConfig)
		**out = **in
	}
}

// DeepCopyInto is a deepcopy function, copying the receiver, writing into out. in must be non-nil.
func (in *MariaDBRestoreStatus) DeepCopyInto(out *MariaDBRestoreStatus) {
	*out = *in
	if in.Conditions != nil {
		in, out := &in.Conditions, &out.Conditions
		*out = make([]v1.Condition, len(*in))
		for i := range *in {
			(*in)[i].DeepCopyInto(&(*out)[i])
		}
	}
	if in.RestoreStartTime != nil {
		in, out := &in.RestoreStartTime, &out.RestoreStartTime
		*out = (*in).DeepCopy()
	}
	if in.RestoreCompletionTime != nil {
		in, out := &in.RestoreCompletionTime, &out.RestoreCompletionTime
		*out = (*in).DeepCopy()
	}
	if in.ReplicationStatus != nil {
		in, out := &in.ReplicationStatus, &out.ReplicationStatus
		*out = new(ReplicationStatus)
		(*in).DeepCopyInto(*out)
	}
	if in.RestoreProgress != nil {
		in, out := &in.RestoreProgress, &out.RestoreProgress
		*out = new(RestoreProgressStatus)
		(*in).DeepCopyInto(*out)
	}
	if in.CompletedAt != nil {
		in, out := &in.CompletedAt, &out.CompletedAt
		*out = (*in).DeepCopy()
	}
}

// DeepCopyInto is a deepcopy function, copying the receiver, writing into out. in must be non-nil.
func (in *S3Source) DeepCopyInto(out *S3Source) {
	*out = *in
	out.CredentialsSecret = in.CredentialsSecret
	if in.TLS != nil {
		in, out := &in.TLS, &out.TLS
		*out = new(S3TLSConfig)
		**out = **in
	}
}

// DeepCopyInto is a deepcopy function, copying the receiver, writing into out. in must be non-nil.
func (in *ReplicationConfig) DeepCopyInto(out *ReplicationConfig) {
	*out = *in
	out.Master = in.Master
	if in.BinlogPosition != nil {
		in, out := &in.BinlogPosition, &out.BinlogPosition
		*out = new(BinlogPosition)
		**out = **in
	}
}

// DeepCopyInto is a deepcopy function, copying the receiver, writing into out. in must be non-nil.
func (in *ReplicationStatus) DeepCopyInto(out *ReplicationStatus) {
	*out = *in
	if in.SecondsBehindMaster != nil {
		in, out := &in.SecondsBehindMaster, &out.SecondsBehindMaster
		*out = new(int64)
		**out = **in
	}
}

// DeepCopyInto is a deepcopy function, copying the receiver, writing into out. in must be non-nil.
func (in *RestoreProgressStatus) DeepCopyInto(out *RestoreProgressStatus) {
	*out = *in
	if in.LastUpdateTime != nil {
		in, out := &in.LastUpdateTime, &out.LastUpdateTime
		*out = (*in).DeepCopy()
	}
}
