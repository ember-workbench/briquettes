import {
  associateDestroyableChild,
  destroy,
  isDestroying,
  registerDestructor,
} from '@ember/destroyable';
import { cancel, scheduleOnce } from '@ember/runloop';
import { cached, tracked } from '@glimmer/tracking';
import type { ConversationDetail } from './api/client';
import { TaskObservation } from './api/events';
import { conversationParticipant } from './components/work-item-team';
import type { Delivery } from './services/delivery';
import DeliveryService, { withDeliveries } from './services/delivery';
import Reads, { loadedTasks, retainTerminalTask } from './services/reads';
import { ConnectionState, TaskStatus } from './status';

/** Owns the live reads and interaction state for one visit to a scoped conversation. */
export default class ConversationSession {
  readonly query: ReturnType<Reads['conversation']>;
  readonly item: ReturnType<Reads['item']>;
  @tracked selectedTask?: string;
  @tracked private selected?: ReturnType<Reads['task']>;
  @tracked private observation?: TaskObservation;
  @tracked contextOpen = false;
  @tracked recovery?: Delivery;
  editingMessageID?: string;
  private runningTaskIDs: string[] = [];
  private scheduledSync?: ReturnType<typeof scheduleOnce>;

  constructor(
    owner: object,
    private readonly reads: Reads,
    private readonly delivery: DeliveryService,
    readonly id: string,
    readonly workItemID: string,
  ) {
    associateDestroyableChild(owner, this);
    registerDestructor(this, () => cancel(this.scheduledSync));
    this.query = reads.conversation(this, id, workItemID, this.scheduleSync);
    this.item = reads.item(this, workItemID);
  }

  /** Updates the focused turn as the child route enters, changes models, or exits. */
  selectTask(id?: string) {
    if (id === this.selectedTask) {
      return;
    }
    if (this.selected) {
      destroy(this.selected);
    }
    this.selectedTask = id;
    this.selected = id
      ? this.reads.task(this, this.id, id, this.workItemID, this.scheduleSync)
      : undefined;
    this.scheduleSync();
  }

  @cached get canonicalTasks() {
    const tasks = loadedTasks(this.query.data?.pages);
    const selected = this.selected?.data;
    if (selected) {
      const index = tasks.findIndex((task) => task.id === selected.id);
      if (index < 0) {
        tasks.push(selected);
      } else {
        tasks[index] = retainTerminalTask(tasks[index], selected);
      }
    }
    return tasks;
  }

  @cached get local() {
    return this.delivery.deliveries.filter(
      (delivery) => delivery.contextID === this.id && delivery.workItemID === this.workItemID,
    );
  }

  @cached get pendingDetail(): ConversationDetail | undefined {
    const item = this.item.data;
    const participant = conversationParticipant(item, this.id);
    if (!this.local.length && (!this.query.isPending || !participant)) {
      return undefined;
    }
    const { expertID, isForeman } = participant ?? { expertID: '', isForeman: false };
    return {
      id: this.id,
      name: item?.title ?? 'Foreman',
      expert_id: expertID,
      is_foreman: isForeman,
      work_item_id: item?.id,
      tasks: [],
    };
  }

  @cached get tasks() {
    return withDeliveries(this.canonicalTasks, this.local);
  }

  get connection() {
    return this.observation?.state ?? ConnectionState.Synced;
  }

  private scheduleSync = () => {
    if (!this.reads.isServer) {
      this.scheduledSync = scheduleOnce('afterRender', this, this.sync);
    }
  };

  private sync() {
    this.scheduledSync = undefined;
    if (isDestroying(this)) {
      return;
    }

    this.delivery.observe(this.id, this.canonicalTasks);
    const running = this.tasks
      .filter((task) => TaskStatus.valueFor(task.status)?.running)
      .map((task) => task.id)
      .sort();
    if (
      running.length === this.runningTaskIDs.length &&
      running.every((id, index) => id === this.runningTaskIDs[index])
    ) {
      return;
    }

    if (this.observation) {
      destroy(this.observation);
    }
    this.runningTaskIDs = running;
    this.observation = running.length
      ? new TaskObservation(this, this.reads, this.id, running)
      : undefined;
  }
}
