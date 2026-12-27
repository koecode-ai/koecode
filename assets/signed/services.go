// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: MIT

package signed

// The facts about KoeCode's services that the service, the push relay, the
// engine and the apps share. This file is their one source: Go reads it, and
// assets/pro/services.json, generated from it, is what the apps read.

// AppPlatform is a platform an app installation declares at sign-in.
type AppPlatform struct {
	Name string `json:"name"`
	// Computer is a Mac or desktop app's platform. Only a computer's
	// installation buys or manages a subscription, opens an account at its
	// sign-in and frees another installation; a phone's never does.
	Computer bool `json:"computer"`
}

// AppPlatforms are every platform an app installation may declare.
var AppPlatforms = []AppPlatform{
	{Name: "macos", Computer: true},
	{Name: "ios"},
	{Name: "ipados"},
	{Name: "android"},
	{Name: "linux", Computer: true},
	{Name: "windows", Computer: true},
}

// AppPlatformOf is the platform named name, if it is one of AppPlatforms.
func AppPlatformOf(name string) (AppPlatform, bool) {
	for _, p := range AppPlatforms {
		if p.Name == name {
			return p, true
		}
	}
	return AppPlatform{}, false
}

// ReleasePushRelayAudience is the canonical host name of the push relay a
// release build talks to. Every request is signed for this audience, which
// must match the host of ReleasePushRelayURL.
const ReleasePushRelayAudience = "jps3nuvbgdikuuct35e3uvunhq0zfdvz.lambda-url.eu-central-1.on.aws"

// ReleasePushRelayURL is the base URL of that relay, without a trailing slash.
const ReleasePushRelayURL = "https://" + ReleasePushRelayAudience

// PushRelayMaxItems is the push relay's cap on the items of one request: the
// pushes of one send, and the engines of one account-mode register. An app
// paired with more engines registers them in several calls; an engine with
// more devices sends in several batches.
const PushRelayMaxItems = 20

// The push relay's names of the APNs environments (docs/push.md,
// contract «POST /v1/register»): where a device token was issued, and so
// where the relay pushes to it.
const (
	PushRelayAPNsSandbox    = "sandbox"
	PushRelayAPNsProduction = "production"
)

// APNsEnvironment is one APNs environment by both its names: KoeWire's
// (ApnsEnvironment, what an app tells its engine) and the push relay's.
type APNsEnvironment struct {
	KoeWire string `json:"koewire"`
	Relay   string `json:"relay"`
}

// APNsEnvironments are every APNs environment the push relay pushes to.
var APNsEnvironments = []APNsEnvironment{
	{KoeWire: "development", Relay: PushRelayAPNsSandbox},
	{KoeWire: "production", Relay: PushRelayAPNsProduction},
}

// PushRelayAPNsEnvironment is the relay's name of the environment KoeWire
// calls koewire, if the relay pushes to it.
func PushRelayAPNsEnvironment(koewire string) (string, bool) {
	for _, e := range APNsEnvironments {
		if e.KoeWire == koewire {
			return e.Relay, true
		}
	}
	return "", false
}

// KoeWireAPNsEnvironment is KoeWire's name of the environment the relay
// calls relay, if it is one of APNsEnvironments.
func KoeWireAPNsEnvironment(relay string) (string, bool) {
	for _, e := range APNsEnvironments {
		if e.Relay == relay {
			return e.KoeWire, true
		}
	}
	return "", false
}

// ReleaseAccountsAudience is the canonical host name of the accounts service
// a release build of an app talks to: the audience of
// every signed request to it, and the host of ReleaseAccountsURL.
const ReleaseAccountsAudience = "billing.koecode.ai"

// ReleaseAccountsURL is the base URL of that service, without a trailing
// slash.
const ReleaseAccountsURL = "https://" + ReleaseAccountsAudience

// ReleaseAccountsKeys are the service's published signing keys
// ("ed25519:<base64>", as GET /v1/keys lists them), the only keys a release
// build of an app trusts in a proof of Pro. Rotating a key means adding the
// new one here a release before the service signs with it. While the list is
// empty a release build would never have Pro, so the apps' release builds
// fail on it (the Apple apps: apple/scripts/build-pro-services.sh).
var ReleaseAccountsKeys = []string{
	"ed25519:GqbIZz5MN2zhFdG0b8H7AmBmHrd0F5bIIM1AVjSxuyw=",
}
