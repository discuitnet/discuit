import { useSelector } from 'react-redux';
import Feed from '../components/Feed';
import { FeedItem } from '../slices/feedsSlice';
//import { isInfiniteScrollingDisabled } from './Settings/devicePrefs';
import { MainState } from '../slices/mainSlice';
import { MemorizedPostCard } from '../components/PostCard/PostCard';
import { mfetchjson } from '../helper';
import { Comment } from '../serverTypes';
import { RootState } from '../store';
import { Post } from '../slices/postsSlice';
import { MemorizedComment } from './User/Comment';

/*
interface SiteEditsState {
  comments: Comment[] | null;
  next: string | null;
}*/

interface EditFeedAPIResponse {
  items: {
    type: string;
    item: unknown;
  }[];
  next: string | null;
}


export default function Edits() {
  const feedId = '/api/edited?limit=3'; // partial endpoint
  const layout = useSelector<RootState>((state) => state.main.feedLayout) as string;
  const compact = layout === 'compact';
  const viewer = useSelector<RootState>((state) => state.main.user) as MainState['user'];


  function sleep(time: any) {
    return new Promise((resolve) => setTimeout(resolve, time));
  }

  const handleFeedFetch = async (next: string | null | undefined = null) => {
    await sleep(10000); // Sleep for 2 seconds
    console.log("handleFeedFetch", next);
    const url = next === null ? feedId : `${feedId}&next=${next}`;
    const res = (await mfetchjson(url)) as EditFeedAPIResponse;
    const items = (res.items || []).map((item) => {
      if (item.type === 'post') {
        const post = item.item as Post;
        return new FeedItem(post, 'post', post.id);
      }
      if (item.type === 'comment') {
        const comment = item.item as Comment;
        return new FeedItem(comment, 'comment', comment.id);
      }
      throw new Error('unknown edit-feed item type');
    });

    return {
      items,
      next: res.next,
    };
  };

  const handleRenderItem = (item: FeedItem) => {
    if (item.type === 'post') {
      return (
        <MemorizedPostCard
          initialPost={item.item as Post}
          disableEmbeds={Boolean(viewer && viewer.embedsOff)}
          compact={compact}
          feedItemKey={item.key}
        />
      );
    }
    if (item.type === 'comment') {
      return <MemorizedComment comment={item.item as Comment} />;
    }
  };

  return (
    <Feed
      className="posts-feed"
      feedId={feedId}
      onFetch={handleFeedFetch}
      onRenderItem={handleRenderItem}
      infiniteScrollingDisabled={false} //isInfiniteScrollingDisabled()
      compact={compact}
    />
  )
}
