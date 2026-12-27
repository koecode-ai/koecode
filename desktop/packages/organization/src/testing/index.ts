/*
 * The domains @koe/organization adds to the fake engine of @koe/testing, for its tests and those
 * of any package that needs them. Nothing here ships in the app.
 */
export { FakeTasks, fakeTasks } from "./fakeTasks";
export { FakePlans, type FakePlansSeed, FakePower, fakePlans, fakePower } from "./fakePlans";
export { plan, planStep, planUuid, stepUuid, summaryOf } from "./planFixtures";
export { LONG_PLAN_CONTRACT, LONG_PLAN_FAILED_REVIEW, LONG_PLAN_ID, type LongPlanMoment, longPlan, longStepId } from "./planLongFixture";
export { FakeKnowledge, type FakeKnowledgeDoc, fakeKnowledge, slugOf } from "./fakeKnowledge";
export { FakeProject, MAX_PROJECT_CONTEXT, cleanContext, fakeProject, isPicture } from "./fakeProject";
export { FakeMcp, type FakeMcpProject, type FakeMcpSeed, FakeSessionLifecycle, type FakeToolListing, MASK, fakeMcp, fakeSessionLifecycle } from "./fakeMcp";
