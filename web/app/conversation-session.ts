import {
  associateDestroyableChild,
  destroy,
  isDestroying,
  registerDestructor,
} from '@ember/destroyable';
import { cancel, scheduleOnce } from '@ember/runloop';
import { cached, tracked } from '@glimmer/tracking';
import { TaskObservation } from './api/events';
import type { Delivery } from './services/delivery';
import DeliveryService, { withDeliveries } from './services/delivery';
import Reads, { loadedTasks, retainTerminalTask } from './services/reads';
import { ConnectionState, TaskStatus } from './status';

/** Owns the live reads and interaction state for one visit to a scoped conversation. */
export default class ConversationSession {
  readonly query: ReturnType<Reads['conversation']>;
  @tracked item?: ReturnType<Reads['item']>;
  @tracked selectedTask?: string;
  @tracked private selected?: ReturnType<Reads['task']>;
  @tracked private observation?: TaskObservation;
  @tracked contextOpen = false;
  @tracked recovery?: Delivery;
  editingMessageID?: string;
  private workItemID?: string;
  private runningTaskIDs: string[] = [];
  private scheduledSync?: ReturnType<typeof scheduleOnce>;

  constructor(
    owner: object,
    private readonly reads: Reads,
    private readonly delivery: DeliveryService,
    readonly id: string,
    readonly scope: string,
  ) {
    associateDestroyableChild(owner, this);
    registerDestructor(this, () => cancel(this.scheduledSync));
    this.query = reads.conversation(this, id, scope, this.scheduleSync);
  }

  /** Updates the focused turn as the child route enters, changes models, or exits. */
  selectTask(id?: string) {
    if (id === this.selectedTask) return;
    if (this.selected) destroy(this.selected);
    this.selectedTask = id;
    this.selected = id
      ? this.reads.task(this, this.id, id, this.scope, this.scheduleSync)
      : undefined;
    this.scheduleSync();
  }

  @cached get canonicalTasks() {
    const tasks = loadedTasks(this.query.data?.pages);
    const selected = this.selected?.data;
    if (selected) {
      const index = tasks.findIndex((task) => task.id === selected.id);
      if (index < 0) tasks.push(selected);
      else tasks[index] = retainTerminalTask(tasks[index], selected);
    }
    return tasks;
  }

  @cached get local() {
    return this.delivery.deliveries.filter((delivery) => delivery.contextID === this.id);
  }

  @cached get tasks() {
    return withDeliveries(this.canonicalTasks, this.local);
  }

  get connection() {
    return this.observation?.state ?? ConnectionState.Synced;
  }

  private scheduleSync = () => {
    this.scheduledSync = scheduleOnce('actions', this, this.sync);
  };

  private sync() {
    this.scheduledSync = undefined;
    if (isDestroying(this)) return;

    const workItemID = this.query.data?.pages[0]?.work_item_id;
    if (workItemID !== this.workItemID) {
      if (this.item) destroy(this.item);
      this.workItemID = workItemID;
      this.item = workItemID ? this.reads.item(this, workItemID) : undefined;
    }

    this.delivery.observe(this.id, this.canonicalTasks);
    const running = this.tasks
      .filter((task) => TaskStatus.valueFor(task.status)?.running)
      .map((task) => task.id)
      .sort();
    if (
      running.length === this.runningTaskIDs.length &&
      running.every((id, index) => id === this.runningTaskIDs[index])
    )
      return;

    if (this.observation) destroy(this.observation);
    this.runningTaskIDs = running;
    this.observation = running.length
      ? new TaskObservation(this, this.reads, this.id, running)
      : undefined;
  }
}
