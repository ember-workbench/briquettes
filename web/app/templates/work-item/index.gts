import type { TOC } from '@ember/component/template-only';
import { array } from '@ember/helper';
import { WorkDetail } from '../../components/work-pages';
import type WorkItemRoute from '../../routes/work-item';

const WorkItem: TOC<{ Args: { model: ReturnType<WorkItemRoute['model']> } }> = <template>
  {{#each (array @model.id) as |id|}}
    <WorkDetail @id={{id}} />
  {{/each}}
</template>;

export default WorkItem;
