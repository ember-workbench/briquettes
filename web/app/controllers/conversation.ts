import Controller from '@ember/controller';
import { tracked } from '@glimmer/tracking';
import type ConversationSession from '../conversation-session';

export default class ConversationController extends Controller {
  queryParams = ['work_item_id'];
  @tracked work_item_id = '';
  @tracked session?: ConversationSession;
}
