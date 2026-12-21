import { AgentProfile } from '../components/agent-pages';
import type { TemplateOnlyComponent } from '@ember/component/template-only';
const Agent: TemplateOnlyComponent<{ Args: { model: { id: string } } }> = <template>
  <AgentProfile @id={{@model.id}} />
</template>;
export default Agent;
