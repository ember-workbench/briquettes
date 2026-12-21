import Route from '@ember/routing/route';
export default class RepositoriesRoute extends Route {
  queryParams = { team: { refreshModel: true } };
  model({ team }: { team: string }) {
    return { team };
  }
}
