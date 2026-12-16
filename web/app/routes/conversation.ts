import { destroy } from '@ember/destroyable';
import Route from '@ember/routing/route';
import type RouteInfo from '@ember/routing/route-info';
import type RouterService from '@ember/routing/router-service';
import type Transition from '@ember/routing/transition';
import { service } from '@ember/service';
import ConversationSession from '../conversation-session';
import type ConversationController from '../controllers/conversation';
import type DeliveryService from '../services/delivery';
import type Reads from '../services/reads';

function selectedTask(route?: RouteInfo | null) {
  const task = route?.find((info) => info.name === 'conversation.turn')?.params?.task;
  return typeof task === 'string' ? task : undefined;
}

export default class ConversationRoute extends Route {
  @service declare reads: Reads;
  @service declare delivery: DeliveryService;
  @service declare router: RouterService;

  queryParams = { work_item_id: { refreshModel: true } };

  model({ id, work_item_id = '' }: { id: string; work_item_id?: string }) {
    return { id, scope: work_item_id };
  }

  setupController(
    controller: ConversationController,
    model: ReturnType<this['model']>,
    transition?: Transition,
  ) {
    super.setupController(controller, model, transition);
    const { id, scope } = model;
    let session = controller.session;
    if (!session || session.id !== id || session.scope !== scope) {
      if (session) destroy(session);
      session = new ConversationSession(this, this.reads, this.delivery, id, scope);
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
    if (!isExiting || !controller.session) return;
    destroy(controller.session);
    controller.session = undefined;
  }

  private syncSelectedTask = () => {
    const controller = this.controller as ConversationController;
    controller.session?.selectTask(selectedTask(this.router.currentRoute));
  };
}
