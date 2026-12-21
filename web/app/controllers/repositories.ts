import Controller from '@ember/controller';
import { tracked } from '@glimmer/tracking';
export default class RepositoriesController extends Controller {
  queryParams = ['team'];
  @tracked team = '';
}
