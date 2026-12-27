/*
 * @koe/account: the KoeCode account of the desktop app. The proof of Pro and its rule,
 * read from assets/pro by the tests; the signed client of the accounts service, through the core (koe-account),
 * which keeps the installation key; the one holder of the Pro state; buying through the service; Settings › Account.
 */
export { type ProFeature, type ProInputs, type ProState, type ProofCheck, type ProofReason, type ProofVerdict, SKEW_SECONDS, checkProof, engineIdOf, proState, proofEnd } from "./ProProof";
export { type RequestParts, newNonce, requestString, signatureHeaders } from "./SignedRequest";
export { ACCOUNT_PLUGIN, type AccountCore, type AccountService, CoreError, type CoreFailureKind, type CoreResponse, type Installation, tauriAccountCore } from "./AccountCore";
export { type AccountAnswer, AccountClient, type AccountDevice, type Checkout, type Plan, ServiceError, accountAnswerOf } from "./AccountClient";
export {
  Account,
  type AccountFailure,
  type AccountOptions,
  type AccountView,
  CODE_DIGITS,
  REFRESH_INTERVAL_MS,
  type SignInStep,
  looksLikeAnAddress,
  storedAccountOf,
} from "./Account";
export { type StripePageKind, checkoutWait, isStripePage } from "./StripePage";
export { bindAccount, bindHiddenEnginesNotice, boundAccount, useAccount, useHiddenEnginesNotice } from "./bound";
export { HiddenEnginesNotice, type HiddenEnginesNoticeOptions, allowsSeveralEngines, hiddenEngineIds, hiddenNotice } from "./HiddenEnginesNotice";
export { ACCOUNT_FEATURE_ID, accountFeature } from "./feature";
