import { UserManager, WebStorageStateStore } from "oidc-client-ts";
import { authEnabled, loadConfig } from "./config";

// Cognito の認可コードフロー(PKCE)でサインインする。トークンはタブを閉じると消える。

let manager: Promise<UserManager> | undefined;

function userManager() {
  return (manager ??= loadConfig().then(
    (config) =>
      new UserManager({
        authority: config.authority,
        client_id: config.clientId,
        redirect_uri: `${location.origin}/`,
        response_type: "code",
        scope: "openid profile",
        userStore: new WebStorageStateStore({ store: sessionStorage }),
      }),
  ));
}

/** 戻り先はこのサイトの中に限る。 */
export function returnPath(state: unknown): string {
  return typeof state === "string" && state.startsWith("/") && !state.startsWith("//") && !state.startsWith("/\\")
    ? state
    : "/";
}

export type SignInState = "ready" | "login" | "redirect";

/** ready: サインイン済み。login: ログイン画面を出す。redirect: 画面を移動中。 */
export async function signIn(): Promise<SignInState> {
  if (!authEnabled) return "ready";
  const users = await userManager();
  const params = new URLSearchParams(location.search);
  if (params.has("state") && (params.has("code") || params.has("error"))) {
    const user = await users.signinRedirectCallback();
    location.replace(returnPath(user.state));
    return "redirect";
  }
  return (await accessToken()) ? "ready" : "login";
}

/** ログイン画面のボタン。サインイン画面へ移る。 */
export async function startSignIn() {
  if (!authEnabled) return location.assign("/");
  const [users, config] = await Promise.all([userManager(), loadConfig()]);
  await users.signinRedirect({
    state: location.pathname + location.search,
    extraQueryParams: config.identityProvider ? { identity_provider: config.identityProvider } : undefined,
  });
}

/** 期限が切れていれば更新する。取れなければ undefined。 */
export async function accessToken(): Promise<string | undefined> {
  if (!authEnabled) return undefined;
  const users = await userManager();
  let user = await users.getUser();
  if (user?.expired) user = await users.signinSilent().catch(() => null);
  return user?.access_token;
}

/** プロフィール画像の URL。https だけを通す。 */
export function safePictureUrl(value: unknown): string | undefined {
  if (typeof value !== "string") return undefined;
  try {
    return new URL(value).protocol === "https:" ? value : undefined;
  } catch {
    return undefined;
  }
}

/** サインインしたアカウント(Google など)のプロフィール画像。無ければ undefined。 */
export async function userPicture(): Promise<string | undefined> {
  if (!authEnabled) return undefined;
  const user = await (await userManager()).getUser();
  return safePictureUrl(user?.profile.picture);
}

export async function signOut() {
  const config = await loadConfig();
  await (await userManager()).removeUser();
  // Cognito は OIDC の end_session を持たないので、ログアウト用の URL に移る。
  const params = new URLSearchParams({ client_id: config.clientId, logout_uri: `${location.origin}/` });
  location.assign(`${config.cognitoDomain}/logout?${params}`);
}
