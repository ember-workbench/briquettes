# Chart schema fixtures

The RemoteMCPServer fixture comes from the served v1alpha3 CRD at
[kagent revision 558e3d761d8e](https://github.com/kagent-dev/kagent/tree/558e3d761d8e/helm/kagent-crds/templates).
The chart targets kagent 1.1.0. The Deployment fixture uses the Kubernetes
1.35 resource schema.

The fixtures omit descriptions, defaults, and Kubernetes extensions. They reject
unknown fields on objects with declared properties. kagent and Kubernetes perform
additional admission checks.

`TestChartRenderedNativeSchemas` validates the rendered Deployment and
RemoteMCPServer against these fixtures.
