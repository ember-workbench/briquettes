import Route from '@ember/routing/route';
import type WorkItemRoute from '../work-item';

export default class WorkItemIndexRoute extends Route {
  model() {
    return this.modelFor('work-item') as ReturnType<WorkItemRoute['model']>;
  }
}
