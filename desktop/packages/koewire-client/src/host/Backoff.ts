export interface ReconnectPolicy {
  readonly initialDelayMs: number;
  readonly maxDelayMs: number;
}

export function reconnectPolicy(changes: Partial<ReconnectPolicy> = {}): ReconnectPolicy {
  const policy = { initialDelayMs: 500, maxDelayMs: 10_000, ...changes };
  if (!(policy.initialDelayMs > 0 && policy.maxDelayMs >= policy.initialDelayMs)) throw new RangeError("Bad delays");
  return Object.freeze(policy);
}

export class Backoff {
  private delay: number;
  private readonly policy: ReconnectPolicy;

  constructor(policy = reconnectPolicy()) {
    this.policy = policy;
    this.delay = policy.initialDelayMs;
  }

  next(): number {
    const delay = this.delay;
    this.delay = Math.min(delay * 2, this.policy.maxDelayMs);
    return delay;
  }

  reset(): void {
    this.delay = this.policy.initialDelayMs;
  }
}
