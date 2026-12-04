import { ApiError } from "../api/error.js";
import { getProfile, getStoredUser, setProfile } from "../core/session.js";
import { clone } from "./util.js";

// Демо-режим работает без сервера: гостевой аккаунт (см. core/guest.js) хранится
// в localStorage этого браузера, пароль - как SHA-256 от соли и пароля.
const ACCOUNTS_KEY = "podbor.demo_accounts";
const SESSION_DAYS = 7;
const MIN_PASSWORD = 8;
const USERNAME_RE = /^[\p{L}\p{Nd}_.-]{3,32}$/u;

const DEFAULT_PROFILE = {
  target_title: "Backend-разработчик на Go",
  target_grade: "middle",
  cities: ["Москва"],
  work_formats: ["remote", "hybrid"],
  salary_from: 200000,
  tone: "neutral",
  resume_status: "none",
  skills: [
    { id: 1, name: "Go" },
    { id: 2, name: "PostgreSQL" },
    { id: 3, name: "Docker" },
  ],
};

export function currentProfile() {
  return getProfile() ?? clone(DEFAULT_PROFILE);
}

export async function login(body) {
  const username = String(body.username ?? "").trim();
  const password = String(body.password ?? "");
  if (!username || !password) throw new ApiError(400, "validation_error", "Укажите логин и пароль");

  const accounts = await loadAccounts();
  const account = accounts[username.toLowerCase()];
  if (!account) throw new ApiError(404, "account_not_found", "Аккаунт с таким логином не найден");
  if ((await hashPassword(account.salt, password)) !== account.hash) {
    throw new ApiError(401, "invalid_credentials", "Неверный логин или пароль");
  }
  return session(publicUser(account));
}

export async function register(body) {
  const username = String(body.username ?? "").trim();
  const password = String(body.password ?? "");
  if (!USERNAME_RE.test(username)) {
    throw new ApiError(400, "validation_error", "Логин: 3-32 символа, буквы, цифры, _ . -");
  }
  if ([...password].length < MIN_PASSWORD) {
    throw new ApiError(400, "validation_error", "Пароль должен быть не короче 8 символов");
  }

  const accounts = await loadAccounts();
  const key = username.toLowerCase();
  if (accounts[key]) throw new ApiError(409, "username_taken", "Этот логин уже занят");

  const ids = Object.values(accounts).map((a) => a.id);
  const salt = randomSalt();
  const account = {
    id: Math.max(0, ...ids) + 1,
    username,
    full_name: username,
    is_admin: false,
    salt,
    hash: await hashPassword(salt, password),
  };
  accounts[key] = account;
  saveAccounts(accounts);
  return session(publicUser(account));
}

export function me() {
  return { ...requireUser(), profile: currentProfile() };
}

export function patchMe(body) {
  const { skill_names: skillNames, ...rest } = body ?? {};
  const profile = { ...currentProfile(), ...rest };
  if (Array.isArray(skillNames)) profile.skills = skillNames.map((name, index) => ({ id: index + 1, name }));
  setProfile(profile);
  return { ...requireUser(), profile };
}

function session(user) {
  return {
    access_token: `stub.${btoa(encodeURIComponent(user.username))}.demo`,
    token_type: "Bearer",
    expires_at: new Date(Date.now() + SESSION_DAYS * 864e5).toISOString(),
    user,
  };
}

function requireUser() {
  const user = getStoredUser();
  if (!user) throw new ApiError(401, "unauthorized", "Войдите в аккаунт");
  return user;
}

function publicUser({ id, username, full_name: fullName, is_admin: isAdmin }) {
  return { id, username, full_name: fullName, is_admin: isAdmin };
}

async function loadAccounts() {
  try {
    return JSON.parse(localStorage.getItem(ACCOUNTS_KEY) ?? "{}") ?? {};
  } catch {
    return {};
  }
}

function saveAccounts(accounts) {
  try {
    localStorage.setItem(ACCOUNTS_KEY, JSON.stringify(accounts));
  } catch {}
}

function randomSalt() {
  const bytes = new Uint8Array(16);
  crypto.getRandomValues(bytes);
  return toHex(bytes);
}

async function hashPassword(salt, password) {
  const data = new TextEncoder().encode(`${salt}:${password}`);
  if (crypto.subtle) return toHex(new Uint8Array(await crypto.subtle.digest("SHA-256", data)));
  // file:// и другие небезопасные контексты: crypto.subtle недоступен, берём FNV-1a.
  let h = 0x811c9dc5;
  for (const byte of data) h = Math.imul(h ^ byte, 0x01000193) >>> 0;
  return `fnv:${h.toString(16)}`;
}

function toHex(bytes) {
  return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
}
