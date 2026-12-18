import Controller from '@ember/controller';
import { tracked } from '@glimmer/tracking';
import type ConversationSession from '../../conversation-session';

export default class ConversationController extends Controller {
  @tracked session?: ConversationSession;
}
