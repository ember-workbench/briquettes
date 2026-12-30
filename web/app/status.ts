import { Enum } from '@real-enums/core';
import type { IconNode } from '@ember-joinery/ember/components/icon';
import { AlertCircle, Check, Circle, LoaderCircle, Pause, Square } from 'lucide';

export class BadgeStatus extends Enum {
  constructor(
    value: string,
    readonly icon: IconNode = Circle,
    private readonly displayLabel?: string,
  ) {
    super(value);
  }

  override get label() {
    return this.displayLabel ?? super.label;
  }
}

export class TaskStatus extends BadgeStatus {
  static readonly Submitted = TaskStatus.of('submitted', Circle, 'Queued');
  static readonly Working = TaskStatus.of('working', LoaderCircle);
  static readonly InputRequired = TaskStatus.of('input_required', Pause, 'Needs your input');
  static readonly AuthRequired = TaskStatus.of('auth_required', Pause, 'Authentication required');
  static readonly Completed = TaskStatus.of('completed', Check);
  static readonly Canceled = TaskStatus.of('canceled', Square);
  static readonly Failed = TaskStatus.of('failed', AlertCircle);
  static readonly Rejected = TaskStatus.of('rejected', AlertCircle);
  static readonly Unspecified = TaskStatus.of('unspecified', Circle, 'Unknown');

  get running() {
    return this === TaskStatus.Submitted || this === TaskStatus.Working;
  }

  get waiting() {
    return this === TaskStatus.InputRequired || this === TaskStatus.AuthRequired;
  }

  get terminal() {
    return (
      this === TaskStatus.Completed ||
      this === TaskStatus.Canceled ||
      this === TaskStatus.Failed ||
      this === TaskStatus.Rejected
    );
  }
}

export class WorkStatus extends BadgeStatus {
  static readonly Pending = WorkStatus.of('pending', LoaderCircle);
  static readonly Failed = WorkStatus.of('failed', AlertCircle);
  static readonly Open = WorkStatus.of('open');
  static readonly Completed = WorkStatus.of('completed', Check);
  static readonly Canceled = WorkStatus.of('canceled', Square);
  static readonly CancellationRequested = WorkStatus.of(
    'cancellation_requested',
    Circle,
    'Cancellation requested',
  );
}

export class WorkStartupReason extends Enum {
  static readonly Pending = WorkStartupReason.of('foreman_startup_pending');
  static readonly Failed = WorkStartupReason.of('foreman_startup_failed');
}

export function canCancelWork(status?: WorkStatus) {
  return (
    status === WorkStatus.Open || status === WorkStatus.Pending || status === WorkStatus.Failed
  );
}

export class SandboxStatus extends BadgeStatus {
  static readonly Preparing = SandboxStatus.of('preparing', LoaderCircle);
  static readonly Prepared = SandboxStatus.of('prepared', Check);
  static readonly Deleting = SandboxStatus.of('deleting', LoaderCircle);
  static readonly Deleted = SandboxStatus.of('deleted', Square);
  static readonly Error = SandboxStatus.of('error', AlertCircle);
}

export class DeliveryState extends BadgeStatus {
  static readonly Sending = DeliveryState.of('sending', LoaderCircle, 'Sending…');
  static readonly Sent = DeliveryState.of('sent');
  static readonly NotSent = DeliveryState.of('not-sent', AlertCircle, 'Not sent');
  static readonly Unconfirmed = DeliveryState.of(
    'unconfirmed',
    AlertCircle,
    'Delivery unconfirmed',
  );
}

export class ConnectionState extends Enum {
  static readonly Connecting = ConnectionState.of('connecting');
  static readonly Live = ConnectionState.of('live', 'Live agent updates');
  static readonly Recovering = ConnectionState.of(
    'recovering',
    'Live updates interrupted · checking state',
  );
  static readonly Synced = ConnectionState.of('synced');

  constructor(
    value: string,
    readonly subtitle?: string,
  ) {
    super(value);
  }
}

export const taskStatus = (value: string) => TaskStatus.valueFor(value) ?? value;

export function workStatus(value: string, cancellationRequested?: boolean) {
  const status = WorkStatus.valueFor(value);
  return status === WorkStatus.Open && cancellationRequested
    ? WorkStatus.CancellationRequested
    : (status ?? value);
}

export class AgentReadiness extends BadgeStatus {
  static readonly Ready = AgentReadiness.of('ready', Check);
  static readonly Pending = AgentReadiness.of('pending', LoaderCircle, 'Preparing');
  static readonly Failed = AgentReadiness.of('failed', AlertCircle, 'Preparation failed');
  static readonly Unknown = AgentReadiness.of('unknown', Circle, 'Status unknown');
}

export class TeamStatus extends BadgeStatus {
  static readonly Ready = TeamStatus.of('ready', Check, 'Ready');
  static readonly Attention = TeamStatus.of('failed', AlertCircle, 'Needs attention');
  static readonly Warnings = TeamStatus.of('unknown', Circle, 'Warnings');
  static readonly Archived = TeamStatus.of('archived', Circle, 'Archived');
}

export class RepositoryAvailability extends BadgeStatus {
  static readonly Available = RepositoryAvailability.of('ready', Check, 'Available');
  static readonly Unavailable = RepositoryAvailability.of('failed', AlertCircle, 'Unavailable');
  static readonly Archived = RepositoryAvailability.of('archived', Circle, 'Archived');

  static forRepository(repository: { available: boolean; archived: boolean }) {
    if (!repository.available) {
      return RepositoryAvailability.Unavailable;
    }
    return repository.archived ? RepositoryAvailability.Archived : RepositoryAvailability.Available;
  }
}

export class RepositoryAssignment extends Enum {
  static readonly Complete = RepositoryAssignment.of('complete');
  static readonly Incomplete = RepositoryAssignment.of('incomplete');

  static forRepository(repository: { team_id?: string; sandbox_template?: { archived: boolean } }) {
    return repository.team_id &&
      repository.sandbox_template &&
      !repository.sandbox_template.archived
      ? RepositoryAssignment.Complete
      : RepositoryAssignment.Incomplete;
  }
}

export class RepositoryTemplateFeedback extends BadgeStatus {
  static readonly Archived = RepositoryTemplateFeedback.of(
    'archived',
    AlertCircle,
    'Select a new template',
  );
  static readonly Unassigned = RepositoryTemplateFeedback.of(
    'unassigned',
    Circle,
    'Assignment required',
  );
}
