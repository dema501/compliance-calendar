import { Namespace, Context } from "@ory/keto-namespace-types"

class User implements Namespace {}

class Study implements Namespace {
  related: {
    admins: User[]
    coordinators: User[]
    monitors: User[]
    participants: User[]
  }

  permits = {
    view: (ctx: Context): boolean =>
      this.related.admins.includes(ctx.subject) ||
      this.related.coordinators.includes(ctx.subject) ||
      this.related.monitors.includes(ctx.subject) ||
      this.related.participants.includes(ctx.subject),

    switch_participants: (ctx: Context): boolean =>
      this.related.admins.includes(ctx.subject) ||
      this.related.coordinators.includes(ctx.subject),
  }
}

class Site implements Namespace {
  related: {
    study: Study[]
    coordinators: User[]
    monitors: User[]
  }

  permits = {
    view: (ctx: Context): boolean =>
      this.related.coordinators.includes(ctx.subject) ||
      this.related.monitors.includes(ctx.subject) ||
      this.related.study.traverse((s) => s.related.admins.includes(ctx.subject)),
  }
}

class Participant implements Namespace {
  related: {
    site: Site[]
    owner: User[]
  }

  permits = {
    view: (ctx: Context): boolean =>
      this.related.owner.includes(ctx.subject) ||
      this.related.site.traverse((s) => s.permits.view(ctx)),
  }
}
