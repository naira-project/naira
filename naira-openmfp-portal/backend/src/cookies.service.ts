import { Injectable } from '@nestjs/common';
import { AuthTokenData, CookiesService } from '@openmfp/portal-server-lib';
import type { CookieOptions, Request, Response } from 'express';

const AUTH_COOKIE = 'openmfp_auth_cookie';

@Injectable()
export class NairaCookiesService extends CookiesService {
  private readonly allowInsecureLocalhost =
    process.env.ALLOW_INSECURE_LOCALHOST_COOKIES === 'true';

  override setAuthCookie(req: Request, res: Response, tokens: AuthTokenData): void {
    res.cookie(AUTH_COOKIE, tokens.refresh_token, this.options(req));
  }

  override removeAuthCookie(req: Request, res: Response): void {
    res.clearCookie(AUTH_COOKIE, this.options(req));
  }

  private options(req: Request): CookieOptions {
    const insecure =
      this.allowInsecureLocalhost &&
      req.hostname === 'localhost' &&
      req.protocol === 'http';
    return { httpOnly: true, sameSite: 'strict', path: '/', secure: !insecure };
  }
}