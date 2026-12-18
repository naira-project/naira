import { WidgetsContainer } from '@/components/overview/WidgetsContainer';
import { PluginsContainer } from '../components/overview/PluginsContainer';
import { WelcomeBannerIllustration } from '../components/overview/WelcomeBannerIllustration';
import { WelcomeBannerIntro } from '../components/overview/WelcomeBannerIntro';
import { WelcomeBannerTagline } from '../components/overview/WelcomeBannerTagline';

export default function NewOverview() {
  return (
    <div className="flex flex-[1_0_0] flex-col items-center justify-center gap-2.5 self-stretch p-2.5">
      <section className="flex min-h-[198px] items-center justify-center gap-2.5 self-stretch rounded-[10px] bg-solitude py-1 pr-2.5 pl-10">
        <WelcomeBannerIntro />
        <div className="flex min-w-0 flex-1 items-center self-stretch 2xl:w-[566px] 2xl:flex-none">
          <WelcomeBannerIllustration />
          <WelcomeBannerTagline />
        </div>
      </section>
      <div className="flex flex-[1_0_0] flex-col items-start gap-2.5 self-stretch">
        <WidgetsContainer />
        <div className="flex grow items-start justify-center gap-2.5 self-stretch">
          <section aria-label="Recently added" className="min-w-0 flex-[1_0_0] self-stretch" />
          <PluginsContainer />
        </div>
      </div>
    </div>
  );
}
