import type { TOC } from '@ember/component/template-only';
import { ConversationPage } from '../components/conversation-pages';
import type ConversationController from '../controllers/conversation';

const Conversation: TOC<{ Args: { controller: ConversationController } }> = <template>
  {{#if @controller.session}}
    <ConversationPage @session={{@controller.session}} />
  {{/if}}
</template>;

export default Conversation;
