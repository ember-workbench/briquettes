import type { TOC } from '@ember/component/template-only';
import { ConversationPage } from '../../components/conversation-pages';
import type ConversationTurnRoute from '../../routes/conversation/turn';

const ConversationTurn: TOC<{ Args: { model: ReturnType<ConversationTurnRoute['model']> } }> =
  <template>
    <ConversationPage
      @id={{@model.conversation.id}}
      @scope={{@model.conversation.scope}}
      @selectedTask={{@model.task}}
    />
  </template>;

export default ConversationTurn;
