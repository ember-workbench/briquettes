import { RepositoryDirectory } from '../components/repository-pages';
import type { TemplateOnlyComponent } from '@ember/component/template-only';
const Repositories: TemplateOnlyComponent<{ Args: { model: { team: string } } }> = <template>
  <RepositoryDirectory @team={{@model.team}} />
</template>;
export default Repositories;
