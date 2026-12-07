import {
  getAdminFlag,
  getRoleId,
  getToken as getSessionToken,
} from "./session";
import { isTokenValid } from "./jwt";

/**
 * 权限工具类
 *
 * 会话唯一来源是 utils/session(localStorage 会话 + sessionUpdated 事件)。
 * 本文件只保留基于会话的便捷判断;JWT 仅用于 isLoggedIn 的有效期校验。
 */

/**
 * 获取当前用户的token
 * @returns token
 */
export function getToken(): string | null {
  return getSessionToken();
}

/**
 * 获取当前用户的角色ID
 * @returns 角色ID
 */
export function getCurrentUserRoleId(): number | null {
  return getRoleId();
}

/**
 * 判断当前用户是否是管理员
 * @returns 是否是管理员
 */
export function isAdmin(): boolean {
  return getAdminFlag();
}

/**
 * 判断当前用户是否有指定角色
 * @param targetRoleId 目标角色ID
 * @returns 是否有指定角色
 */
export function hasRole(targetRoleId: number): boolean {
  return getRoleId() === targetRoleId;
}

/**
 * 判断当前用户是否已登录且token有效
 * @returns 是否已登录
 */
export function isLoggedIn(): boolean {
  const token = getSessionToken();

  return token ? isTokenValid(token) : false;
}

/**
 * 权限检查装饰器函数
 * @param fn 要执行的函数
 * @param _errorMsg 权限不足时的错误提示
 * @returns 包装后的函数
 */
export function requireAdmin<T extends (...args: any[]) => any>(
  fn: T,
  _errorMsg: string = "权限不足，仅管理员可操作",
): T {
  return ((...args: Parameters<T>) => {
    if (!isAdmin()) {
      return false;
    }

    return fn(...args);
  }) as T;
}
