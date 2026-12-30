# argocd plugin

Plugin argocd collects ArgoCD Application objects and all the Kubernetes resources they manage, as reported in each Application's 'status'. The information is retrieved from the REST API of argocd-server ("/api/v1/applications").

"Application.argocd" Nodes are emitted with a path: "\<cluster-UUID>/\<namespace>/\<name>". Based on a match against the ArgoCD Application's 'spec.destination' subfields, the "\<cluster-UUID>" is set to either $ARGOCD\_DEFAULT\_CLUSTER, or to an appropriate UUID from $ARGOCD\_EXTRA\_CLUSTERS (see: "Environment Variables" section below).

Deployments and Services managed by an ArgoCD Application are emitted as "deployment" and "service" Nodes. Child Applications (app-of-apps ArgoCD pattern) are emitted as "Application.argocd" Nodes. Any other managed resources are emitted as "k8s\_resource" Nodes, with a path: "\<cluster>/\<group>/\<Kind>/\<namespace>/\<name>" (for core API resources, the "\<group>" is emitted as "core"; for cluster-scoped resources, the "\<namespace>" segment is skipped).

For Applications using the Source Hydrator ("spec.sourceHydrator"), both the "drySource" and the "syncSource" are treated as sources of the Application.

## Environment Variables

Cluster UUIDs in ARGOCD\_DEFAULT\_CLUSTER and ARGOCD\_EXTRA\_CLUSTERS env variables should be set to the UUIDs of the "kube-system" namespaces of the clusters. To retrieve such a UUID, run the following command in a cluster:

	kubectl get ns kube-system -o jsonpath='{.metadata.uid}'

Variables:

  - ARGOCD\_BASE\_URL - MANDATORY - base URL of ArgoCD API server.

  - ARGOCD\_DEFAULT\_CLUSTER - MANDATORY - UUID of the cluster ArgoCD is running in, formatted as: "UUID=name", or just: "UUID" (then the name defaults to: "in-cluster"). ArgoCD 'Application' resources with 'spec.destination.name' equal to the "name", or with 'spec.destination.server' equal to: "[https://kubernetes.default.svc](https://kubernetes.default.svc)", will be emitted as Nodes with this UUID in their Path.

  - ARGOCD\_EXTRA\_CLUSTERS (optional) - a list of cluster UUIDs and names (or URLs) to be matched against 'Application.spec.destination.name' or 'Application.spec.destination.server'. To retrieve the names, see: \`argocd cluster list\`; to retrieve the UUIDs, see: \`kubectl get ns kube-system -o jsonpath='{.metadata.uid}'\`. Example: "uuid1=prod,uuid1=[https://prod.example.com:6443,uuid2=staging](https://prod.example.com:6443,uuid2=staging)".

  - ARGOCD\_TOKEN (optional) - ArgoCD API token with read access. A token of a a local ArgoCD account with an "applications, get" RBAC permission is usually good enough. See: \`argocd account generate-token\`.

  - ARGOCD\_HTTP\_TIMEOUT (optional, default 10s) - timeout for ArgoCD API requests.

## Known Limitations

Applications deploying to clusters not listed in ARGOCD\_DEFAULT\_CLUSTER and ARGOCD\_EXTRA\_CLUSTERS are skipped.

Currently, "git\_repository" Nodes representing Application sources are only emitted for URLs recognized as GitHub repository URLs.

TODO:

  - add support for ApplicationSets and AppProjects.
  - "git\_repository" Nodes could support Git hosts other than GitHub.
  - allow configuring custom regexps to recognize Git sources ("repoURL") other than GitHub, and Helm chart sources, to emit Nodes for them.
  - recognize oci:// "repoURL" sources and emit Nodes for them.

---
Readme created from Go doc with [goreadme](https://github.com/posener/goreadme)
