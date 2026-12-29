import { useSelector } from 'react-redux';
import { Comment } from '../serverTypes';
import Feed from '../components/Feed';
import { FeedItem } from '../slices/feedsSlice';
import { isInfiniteScrollingDisabled } from './Settings/devicePrefs';
import { MemorizedComment } from './User/Comment';
import { mfetchjson } from '../helper';
import PageTitle from '../components/PageTitle';
import { RootState } from '../store';
import Sidebar from '../components/Sidebar';

interface SiteCommentsAPIResponse {
  comments: Comment[] | null;
  next: string | null;
}

export default function Comments() {
  const feedId = '/api/comments?limit=25';
  const layout = useSelector<RootState>((state) => state.main.feedLayout) as string;
  const compact = layout === 'compact';

  const handleFeedFetch = async (next: string | null | undefined = null) => {
    const url = next === null ? feedId : `${feedId}&next=${next}`;
    const res = (await mfetchjson(url)) as SiteCommentsAPIResponse;
    const items = (res.comments || []).map((item) => {
      const comment = item as Comment;
      return new FeedItem(comment, 'comment', comment.id);
    });

    return {
      items,
      next: res.next,
    };
  };

  const handleRenderItem = (item: FeedItem) => {
    return <MemorizedComment comment={item.item as Comment} />;
  };

  return (
    <div className="page-content page-home wrap page-grid">
      <PageTitle title="Most recent edits" />
      <meta name="robots" content="noindex" />
      <Sidebar />
      <Feed
        className="posts-feed"
        feedId={feedId}
        onFetch={handleFeedFetch}
        onRenderItem={handleRenderItem}
        infiniteScrollingDisabled={isInfiniteScrollingDisabled()}
        compact={compact}
      />
    </div>
  );
}
