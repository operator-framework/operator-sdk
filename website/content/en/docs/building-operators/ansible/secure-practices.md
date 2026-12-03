---
title: Secure Practices
linkTitle: Secure Practices
weight: 4
description: Harden Ansible-based operators against Jinja2 injection from custom resource values.
---

Ansible-based operators copy values from a watched custom resource into Ansible extra variables. With the default configuration, Ansible evaluates Jinja2 in those strings inside the operator pod, using the operator service account. A user who can create or update the custom resource can embed template syntax in a string field. This is [CVE-2026-92982][cve-2026-92982].

Use both of the controls below:

1. Set `markUnsafe: true` on every watch so Ansible treats custom resource strings as literal data.
2. Add [CEL][k8s-cel] validation rules on the custom resource definition so the API server rejects template syntax before reconciliation.

`markUnsafe` covers every string Ansible receives from the resource. CEL covers the string fields you declare in the schema.

## Mark watched values unsafe

`markUnsafe` defaults to `false`. Set it to `true` on each entry in `watches.yaml`:

```yaml
---
- version: v1alpha1
  group: cache.example.com
  kind: Memcached
  role: memcached
  markUnsafe: true
```

When `markUnsafe` is `true`, the operator walks the values below and wraps every string, including strings nested in maps and lists, as Ansible unsafe data (`{"__ansible_unsafe": "<value>"}`):

- Spec fields passed as extra variables. Keys are still converted to snake_case when `snakeCaseParameters` is `true` (the default).
- The full object variable, `_<group>_<kind>`.
- The spec variable, `_<group>_<kind>_spec`.

`.` and `-` in the group are replaced with `_`. For `cache.example.com` / `Memcached`, the variables are `_cache_example_com_memcached` and `_cache_example_com_memcached_spec`.

Numbers and booleans are left unchanged. Ansible does not evaluate Jinja2 inside unsafe strings, including when a task references them.

The operator author sets the following values, and they stay templatable:

- `vars` on the watch
- `finalizer.vars`
- `ansible_operator_meta` (`name` and `namespace`)

The scaffolded `Dockerfile` copies `watches.yaml` into the operator image. Rebuild and roll out the operator after changing it.

Roles and playbooks that expected Jinja2 inside custom resource strings receive those strings as literal text. Keep templates in the role or playbook, and keep user-supplied fields as data.

The other watch fields are listed in the [watches reference][ansible-watches].

## Reject template syntax with CEL

CEL rules on the custom resource definition reject template syntax at admission time, before the operator reconciles the object. Scaffolded Ansible CRDs leave `spec` open:

```yaml
spec:
  type: object
  x-kubernetes-preserve-unknown-fields: true
```

CEL evaluates declared fields. A rule on `spec` does not see preserved unknown fields. Close the schema, then add a rule on every string.

Edit `config/crd/bases/<group>_<plural>.yaml`. For `apiextensions.k8s.io/v1`, the schema is under `spec.versions[].schema.openAPIV3Schema`. Remove `x-kubernetes-preserve-unknown-fields` from `spec`, declare each field, set `additionalProperties: false`, and reject Jinja2 delimiters on string fields and on items of string arrays:

```yaml
spec:
  description: Spec defines the desired state of Memcached
  type: object
  additionalProperties: false
  required:
    - size
  properties:
    size:
      type: integer
      format: int32
    image:
      type: string
      x-kubernetes-validations:
        - rule: "!self.contains('{{') && !self.contains('}}') && !self.contains('{%') && !self.contains('%}') && !self.contains('{#') && !self.contains('#}')"
          message: must not contain Ansible Jinja2 template syntax
    servers:
      type: array
      items:
        type: string
        x-kubernetes-validations:
          - rule: "!self.contains('{{') && !self.contains('}}') && !self.contains('{%') && !self.contains('%}') && !self.contains('{#') && !self.contains('#}')"
            message: must not contain Ansible Jinja2 template syntax
```

Repeat the string rule on every string field, including strings nested in objects. Apply the updated custom resource definition so the API server enforces the rules.

Structural types such as `integer` and `required` are described in [Custom Resources with OpenAPI Validation][openapi-validation]. Rule syntax is documented in [Kubernetes validation rules][k8s-cel].

CEL does not inspect preserved unknown fields, annotations, or status. A closed schema and these rules limit what the API server accepts. `markUnsafe: true` is still required so any string that reaches Ansible is not templated.

[ansible-watches]: /docs/building-operators/ansible/reference/watches
[cve-2026-92982]: https://access.redhat.com/security/cve/cve-2026-92982
[k8s-cel]: https://kubernetes.io/docs/tasks/extend-kubernetes/custom-resources/custom-resource-definitions/#validation-rules
[openapi-validation]: /docs/building-operators/ansible/reference/advanced_options/#custom-resources-with-openapi-validation
