// Входа и регистрации в интерфейсе нет. Чтобы сервер мог хранить профиль и отклики,
// при первом заходе браузер сам создаёт аккаунт со случайным логином и паролем и
// запоминает их. Когда токен истекает, браузер тихо входит заново с теми же данными.
import { ApiError, getMe, login, register } from "../api/index.js";
import { hasSession, setAccessToken, setProfile, setStoredUser } from "./session.js";

const GUEST_KEY = "podbor.guest";

let pending = null;

// Возвращает true, если аккаунт только что создан (новый посетитель).
export function ensureSession() {
  if (hasSession()) return Promise.resolve(false);
  pending ??= openSession().finally(() => {
    pending = null;
  });
  return pending;
}

async function openSession() {
  let creds = readCreds();
  let created = false;
  let response;

  if (creds) {
    try {
      response = await login(creds.username, creds.password);
    } catch (error) {
      if (!(error instanceof ApiError) || (error.status !== 404 && error.status !== 401)) throw error;
      creds = null;
    }
  }
  if (!response) {
    creds = { username: `guest_${randomHex(6)}`, password: randomHex(16) };
    response = await register(creds);
    saveCreds(creds);
    created = true;
  }

  setAccessToken(response.access_token);
  setStoredUser(response.user);
  try {
    setProfile((await getMe()).profile);
  } catch {}
  return created;
}

function readCreds() {
  try {
    const creds = JSON.parse(localStorage.getItem(GUEST_KEY) ?? "null");
    return creds?.username && creds?.password ? creds : null;
  } catch {
    return null;
  }
}

function saveCreds(creds) {
  try {
    localStorage.setItem(GUEST_KEY, JSON.stringify(creds));
  } catch {}
}

function randomHex(bytes) {
  const buf = new Uint8Array(bytes);
  crypto.getRandomValues(buf);
  return Array.from(buf, (b) => b.toString(16).padStart(2, "0")).join("");
}
