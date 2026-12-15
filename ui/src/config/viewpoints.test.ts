import { describe, expect, it } from 'vitest';
import { findViewpointForKind } from './viewpoints';

describe('findViewpointForKind', () => {
  it.each(['agent', 'agent_card'])('maps %s to the Agents viewpoint', (kind) => {
    expect(findViewpointForKind(kind)?.path).toBe('agents');
  });

  it('returns undefined for a kind without a viewpoint', () => {
    expect(findViewpointForKind('unknown_kind')).toBeUndefined();
  });
});
