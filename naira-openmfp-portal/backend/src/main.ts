import { Logger } from '@nestjs/common';
import { AppModule } from './app.module.js';
import { NestFactory } from '@nestjs/core';
import { NestExpressApplication } from '@nestjs/platform-express';

async function bootstrap() {
  const app = await NestFactory.create<NestExpressApplication>(AppModule);
  if (process.env.ALLOW_INSECURE_LOCALHOST_COOKIES === 'true') {
    Logger.warn(
      'ALLOW_INSECURE_LOCALHOST_COOKIES is enabled. The Secure cookie attribute is omitted only for HTTP requests to localhost; do not enable this in production.',
      'Bootstrap',
    );
  }
  await app.listen(process.env.PORT || 3000);
}
bootstrap();
