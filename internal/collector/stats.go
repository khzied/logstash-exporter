package collector

import "encoding/json"

// nodeInfo is the part of Logstash's "/_node" reply that is exported.
type nodeInfo struct {
	Version string `json:"version"`
	OS      struct {
		Name                string `json:"name"`
		Arch                string `json:"arch"`
		Version             string `json:"version"`
		AvailableProcessors int    `json:"available_processors"`
	} `json:"os"`
	JVM struct {
		VMName    string `json:"vm_name"`
		VMVersion string `json:"vm_version"`
		VMVendor  string `json:"vm_vendor"`
	} `json:"jvm"`
}

// nodeStats is the part of Logstash's "/_node/stats" reply that is exported.
// JVM and Process are pointers so that a reply without them can be rejected.
// Pointer numbers are fields that some Logstash versions, plugins or pipeline
// states do not report: they are left out, not exported as 0.
type nodeStats struct {
	JVM       *jvmStats           `json:"jvm"`
	Process   *processStats       `json:"process"`
	Pipelines map[string]pipeline `json:"pipelines"`
}

type jvmStats struct {
	Threads struct {
		Count     float64 `json:"count"`
		PeakCount float64 `json:"peak_count"`
	} `json:"threads"`
	Mem struct {
		HeapUsedInBytes         float64 `json:"heap_used_in_bytes"`
		HeapCommittedInBytes    float64 `json:"heap_committed_in_bytes"`
		HeapMaxInBytes          float64 `json:"heap_max_in_bytes"`
		NonHeapUsedInBytes      float64 `json:"non_heap_used_in_bytes"`
		NonHeapCommittedInBytes float64 `json:"non_heap_committed_in_bytes"`
		Pools                   struct {
			Old      memPool `json:"old"`
			Young    memPool `json:"young"`
			Survivor memPool `json:"survivor"`
		} `json:"pools"`
	} `json:"mem"`
	GC struct {
		Collectors struct {
			Old   gcCollector `json:"old"`
			Young gcCollector `json:"young"`
		} `json:"collectors"`
	} `json:"gc"`
}

type memPool struct {
	PeakUsedInBytes  float64 `json:"peak_used_in_bytes"`
	UsedInBytes      float64 `json:"used_in_bytes"`
	PeakMaxInBytes   float64 `json:"peak_max_in_bytes"`
	MaxInBytes       float64 `json:"max_in_bytes"`
	CommittedInBytes float64 `json:"committed_in_bytes"`
}

type gcCollector struct {
	CollectionTimeInMillis float64 `json:"collection_time_in_millis"`
	CollectionCount        float64 `json:"collection_count"`
}

type processStats struct {
	OpenFileDescriptors float64 `json:"open_file_descriptors"`
	MaxFileDescriptors  float64 `json:"max_file_descriptors"`
	Mem                 struct {
		TotalVirtualInBytes float64 `json:"total_virtual_in_bytes"`
	} `json:"mem"`
	CPU struct {
		TotalInMillis float64 `json:"total_in_millis"`
	} `json:"cpu"`
}

// pipeline is one entry of "pipelines". A pipeline that failed to start has
// null events, queue and flow.
type pipeline struct {
	Events *struct {
		In                        float64  `json:"in"`
		Filtered                  float64  `json:"filtered"`
		Out                       float64  `json:"out"`
		DurationInMillis          float64  `json:"duration_in_millis"`
		QueuePushDurationInMillis *float64 `json:"queue_push_duration_in_millis"`
	} `json:"events"`
	Flow    map[string]flowValue `json:"flow"`
	Plugins struct {
		Inputs  []plugin `json:"inputs"`
		Filters []plugin `json:"filters"`
		Outputs []plugin `json:"outputs"`
	} `json:"plugins"`
	Reloads struct {
		Successes float64 `json:"successes"`
		Failures  float64 `json:"failures"`
	} `json:"reloads"`
	Queue           *queue           `json:"queue"`
	DeadLetterQueue *deadLetterQueue `json:"dead_letter_queue"`
}

// flowValue is one flow metric (Logstash 8.5 and later). Only the current
// rate is exported: Prometheus derives longer windows itself.
type flowValue struct {
	Current *float64 `json:"current"`
}

// UnmarshalJSON ignores flows that are not objects of numbers, so that a
// new or changed flow cannot make the whole reply unreadable.
func (f *flowValue) UnmarshalJSON(b []byte) error {
	var v struct {
		Current json.RawMessage `json:"current"`
	}
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	var n float64
	if json.Unmarshal(v.Current, &n) == nil {
		f.Current = &n
	}
	return nil
}

type plugin struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Events struct {
		In               *float64 `json:"in"`
		Out              *float64 `json:"out"`
		DurationInMillis *float64 `json:"duration_in_millis"`
	} `json:"events"`
	Matches  *float64 `json:"matches"`
	Failures *float64 `json:"failures"`

	// Reported by the elasticsearch output.
	Documents    map[string]float64 `json:"documents"`
	BulkRequests struct {
		Successes  *float64           `json:"successes"`
		WithErrors *float64           `json:"with_errors"`
		Failures   *float64           `json:"failures"`
		Responses  map[string]float64 `json:"responses"`
	} `json:"bulk_requests"`
}

type queue struct {
	Type   string   `json:"type"`
	Events *float64 `json:"events"`
	// Total size on disk of the persisted queue.
	QueueSizeInBytes *float64 `json:"queue_size_in_bytes"`
	Capacity         struct {
		PageCapacityInBytes *float64 `json:"page_capacity_in_bytes"`
		MaxQueueSizeInBytes *float64 `json:"max_queue_size_in_bytes"`
		MaxUnreadEvents     *float64 `json:"max_unread_events"`
	} `json:"capacity"`
	MaxQueueSizeInBytes *float64 `json:"max_queue_size_in_bytes"`
}

type deadLetterQueue struct {
	QueueSizeInBytes    float64  `json:"queue_size_in_bytes"`
	MaxQueueSizeInBytes *float64 `json:"max_queue_size_in_bytes"`
	DroppedEvents       *float64 `json:"dropped_events"`
	ExpiredEvents       *float64 `json:"expired_events"`
}
