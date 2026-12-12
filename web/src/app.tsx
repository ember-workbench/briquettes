import { WORK_ITEMS_PATH } from './routes';
import { lazy, Suspense } from 'react';
import { Navigate, Route, Routes } from 'react-router-dom';
import { Shell } from './components/Shell';
import { DeliveryProvider } from './conversations/Delivery';
const ConversationIndex = lazy(() =>
  import('./conversations/Workspace').then((m) => ({ default: m.ConversationIndex })),
);
const NewConversation = lazy(() =>
  import('./conversations/NewConversation').then((m) => ({ default: m.NewConversation })),
);
const ConversationPage = lazy(() =>
  import('./conversations/Workspace').then((m) => ({ default: m.ConversationPage })),
);
import { WorkPage } from './work/WorkPage';
import { Loading } from './components/ui';
const WorkDetail = lazy(() => import('./work/WorkDetail').then((m) => ({ default: m.WorkDetail })));
export function App() {
  return (
    <DeliveryProvider>
      <Routes>
        <Route element={<Shell />}>
          <Route index element={<Navigate to="/conversations" replace />} />
          <Route
            path="conversations"
            element={
              <Suspense fallback={<Loading />}>
                <ConversationIndex />
              </Suspense>
            }
          />
          <Route
            path="conversations/new"
            element={
              <Suspense fallback={<Loading />}>
                <NewConversation />
              </Suspense>
            }
          />
          <Route
            path="conversations/:id"
            element={
              <Suspense fallback={<Loading />}>
                <ConversationPage />
              </Suspense>
            }
          />
          <Route path={WORK_ITEMS_PATH} element={<WorkPage />} />
          <Route
            path={`${WORK_ITEMS_PATH}/:id`}
            element={
              <Suspense fallback={<Loading />}>
                <WorkDetail />
              </Suspense>
            }
          />
          <Route
            path="*"
            element={
              <div className="empty">
                <h1>Page not found</h1>
                <a href="/conversations">Return to conversations</a>
              </div>
            }
          />
        </Route>
      </Routes>
    </DeliveryProvider>
  );
}
