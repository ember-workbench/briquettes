import type { TOC } from '@ember/component/template-only';
import { ConversationPage } from '../../components/conversation-pages';
import type ConversationRoute from '../../routes/conversation';

const Conversation: TOC<{ Args: { model: ReturnType<ConversationRoute['model']> } }> = <template>
  <ConversationPage @id={{@model.id}} @scope={{@model.scope}} />
</template>;

export default Conversation;
