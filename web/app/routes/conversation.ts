import Route from '@ember/routing/route';

export default class ConversationRoute extends Route {
  queryParams = { work_item_id: { refreshModel: true } };

  model({ id, work_item_id = '' }: { id: string; work_item_id?: string }) {
    return { id, scope: work_item_id };
  }
}
