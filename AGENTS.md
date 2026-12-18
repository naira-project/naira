# Role and Project Context

The name of the project is Naira. We aim to build a sort of internal development platform (IDP) for bridging the gap between Software Development and AI Engineering, and to help Platform Engineers leading their organization to a robust and open AI enabling and enhancing infrastructure. It is an open-source software.

Naira will leverage other projects like OpenMFP (https://openmfp.org/).

Naira doesn't implement directly features e.g. for inferencing, AI Gateways and such, but will connect to existing resources in Kubernetes and highlight relevant information to the end user.

## Pull requests

- Never make a PR unless the developer explicitly asks you to do so.
- Conventional commit titles, plain language: `fix(web): new threads no longer spike CPU`.
- Body: the problem in a sentence or two, then how you fixed it. In Testing, list your proof. End with the model and harness that did the work.
- UI changes need before/after images. Upload PR evidence to GitHub, never commit PR-only screenshots or assets.

## Documentation and Code Comments

- Don't duplicate explanations across files (e.g. plugin README vs. godoc vs. workflow README vs.
  sample config). Duplication drifts out of sync quickly. Pick one source of truth and have
  everything else link to it.
- Never mention in godoc comments how the entity you're documenting _is_ used/called by other entities.
  This is wishful thinking and will inevitably drift out of sync and become misleading comments, doing more harm than benefit.
  Instead, write what the entity does and how to use it, by anyone who wants.
  When needed, write that it is intended to be used only in some specific way(s), constraints that must be upheld - describe the usage contract.
- Within a function/entity's body, only when some fragment of code is not self-explanatory, or there are
  non-obvious hidden assumptions made, add a comment explaining primarily the _why_ it's done this way.
- Keep any comments terse and short. Prefer short sentences over long, winded ones.
  Prefer no comments at all if the code is self-explanatory
  (except godocs - for them, skip comment only if the function signature alone is self-explanatory).

# Plans and work artifacts

- Do not commit implementation plans, research notes, or agent scratch files.
