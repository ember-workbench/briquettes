import { TeamEditor } from '../components/team-pages';
import { array } from '@ember/helper';
import type { TemplateOnlyComponent } from '@ember/component/template-only';
const Team: TemplateOnlyComponent<{ Args: { model: { id: string } } }> = <template>
  {{#each (array @model.id) key='@identity' as |id|}}<TeamEditor @id={{id}} />{{/each}}
</template>;
export default Team;
