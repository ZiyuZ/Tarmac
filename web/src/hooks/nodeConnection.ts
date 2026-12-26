import type { Node, NodePayload } from '../types';

export type NodeConnection = Pick<
  NodePayload,
  'kind' | 'worker_url' | 'ssh_host' | 'ssh_user' | 'ssh_port'
>;

// Compare the destination that will actually be submitted. A node ID alone
// doesn't prove a replacement worker should receive the saved credential.
export function canKeepCredentials(saved: Node | null, next: NodeConnection): boolean {
  if (!saved || saved.kind !== next.kind) return false;
  if (next.kind === 'direct') {
    return !!next.worker_url && next.worker_url === saved.worker_url;
  }
  return false;
}

// The test endpoint looks up a saved token by ID before checking a password.
// Only the keep choice uses that lookup. Rotation belongs to the save request.
export function connectionTestPayload(payload: NodePayload, keepToken: boolean): Partial<NodePayload> {
  const useStored = keepToken && payload.kind === 'direct' && !payload.password && !payload.token;
  return { ...payload, id: useStored ? payload.id : undefined, rotate_token: undefined };
}
