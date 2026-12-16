import Route from '@ember/routing/route';

export default class WorkItemRoute extends Route {
  model({ id }: { id: string }) {
    return { id };
  }
}
