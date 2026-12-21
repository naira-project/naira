import { Link } from 'react-router';
import { WidgetsContainer } from '@/components/overview/WidgetsContainer';
import { Card } from '@/components/ui/card';
import arrowRight from '../assets/widget-arrow-right.svg';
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
        <Card className="self-stretch border-alice-blue bg-white p-4 text-deep-sapphire">
          <h2 className="text-base font-semibold">
            <Link to="/workspaces" className="flex items-center justify-between hover:underline">
              Workspaces &amp; Clusters
              <img src={arrowRight} alt="" className="size-[22px] shrink-0" />
            </Link>
          </h2>
          <p className="mt-1 text-sm">
            Register Kubernetes clusters with your kubeconfig and test access.
          </p>
        </Card>
      </div>
    </div>
  );
}
