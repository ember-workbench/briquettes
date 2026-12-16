import type { TOC } from '@ember/component/template-only';
import { WorkDetail } from '../components/work-pages';
import type WorkItemRoute from '../routes/work-item';

const WorkItem: TOC<{ Args: { model: ReturnType<WorkItemRoute['model']> } }> = <template>
  <WorkDetail @id={{@model.id}} />
</template>;

export default WorkItem;
