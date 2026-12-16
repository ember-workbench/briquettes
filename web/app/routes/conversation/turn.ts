import Route from '@ember/routing/route';
import type ConversationRoute from '../conversation';

export default class ConversationTurnRoute extends Route {
  model({ task }: { task: string }) {
    const conversation = this.modelFor('conversation') as ReturnType<ConversationRoute['model']>;
    return { conversation, task };
  }
}
