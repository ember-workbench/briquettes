import Service from '@ember/service';
import { tracked } from '@glimmer/tracking';

export default class DraftTransfer extends Service {
  @tracked carried?: { conversationID: string; text: string };
}
