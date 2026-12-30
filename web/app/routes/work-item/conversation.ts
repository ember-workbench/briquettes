import { destroy } from '@ember/destroyable';
import Route from '@ember/routing/route';
import type RouteInfo from '@ember/routing/route-info';
import type RouterService from '@ember/routing/router-service';
import type Transition from '@ember/routing/transition';
import { service } from '@ember/service';
import ConversationSession from '../../conversation-session';
import type ConversationController from '../../controllers/work-item/conversation';
import type DeliveryService from '../../services/delivery';
import type Reads from '../../services/reads';

import type WorkItemRoute from '../work-item';

function selectedTask(route?: RouteInfo | null) {
  const task = route?.find((info) => info.name === 'work-item.conversation.turn')?.params?.task;
  return typeof task === 'string' ? task : undefined;
}

export default class WorkItemConversationRoute extends Route {
  @service declare reads: Reads;
  @service declare delivery: DeliveryService;
  @service declare router: RouterService;
  private session?: ConversationSession;

  model({ context_id = '' }: { context_id?: string }) {
    return {
      id: context_id,
      workItemID: (this.modelFor('work-item') as ReturnType<WorkItemRoute['model']>).id,
    };
  }

  setupController(
    controller: ConversationController,
    model: ReturnType<this['model']>,
    transition?: Transition,
  ) {
    super.setupController(controller, model, transition);
    const session = this.sessionFor(model);
    if (controller.session !== session) {
      controller.session = session;
    }
    session.selectTask(selectedTask(transition?.to));
  }

  activate() {
    this.router.on('routeDidChange', this.syncSelectedTask);
  }

  deactivate() {
    this.router.off('routeDidChange', this.syncSelectedTask);
  }

  resetController(controller: ConversationController, isExiting: boolean) {
    if (!isExiting || !this.session) {
      return;
    }
    destroy(this.session);
    this.session = undefined;
    controller.session = undefined;
  }

  private sessionFor({ id, workItemID }: ReturnType<this['model']>) {
    const current = this.session;
    if (current?.id === id && current.workItemID === workItemID) {
      return current;
    }
    if (current) {
      destroy(current);
    }
    this.session = new ConversationSession(this, this.reads, this.delivery, id, workItemID);
    return this.session;
  }

  private syncSelectedTask = () => {
    this.session?.selectTask(selectedTask(this.router.currentRoute));
  };
}
