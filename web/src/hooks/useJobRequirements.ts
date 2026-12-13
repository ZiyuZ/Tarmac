import { useState } from 'react';
import type { Job } from '../types';

export function useJobRequirements(source?: Job) {
  const [nodeReq, setNodeReq] = useState(source?.node_req || 'auto');
  const [gpus, setGpus] = useState(source?.gpus ?? 0);
  const [minVramMb, setMinVramMb] = useState(source?.min_vram_mb ?? 0);
  const [minDiskGb, setMinDiskGb] = useState(source?.min_disk_gb ?? 0);
  const [requireTagsText, setRequireTagsText] = useState(source?.require_tags?.join(', ') ?? '');
  return {
    nodeReq, setNodeReq, gpus, setGpus, minVramMb, setMinVramMb, minDiskGb, setMinDiskGb,
    requireTagsText, setRequireTagsText,
  };
}

export type JobRequirements = ReturnType<typeof useJobRequirements>;
