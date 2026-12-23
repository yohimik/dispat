import assert from 'node:assert/strict';
import test from 'node:test';
import {
  calculateStillFrame,
  findDemoScene,
  isPausedForReader,
  isScenePlaying,
} from './playback.ts';

const scenes = [{id: 'distribution', title: 'Modes'}, {id: 'pinned', title: 'Pinned'}];

test('finds a registered scene by its id', () => {
  assert.equal(findDemoScene({scenes, id: 'pinned'}).title, 'Pinned');
});

test('an unknown scene id fails with the id and the known ids', () => {
  assert.throws(
    () => findDemoScene({scenes, id: 'distributon'}),
    /demo scene "distributon" is not in the scene registry; known scenes: distribution, pinned/,
  );
});

test('the still is the chosen frame, a third of the way in by default, and never past the end', () => {
  assert.equal(calculateStillFrame({durationInFrames: 300}), 100);
  assert.equal(calculateStillFrame({durationInFrames: 300, stillFrame: 260}), 260);
  assert.equal(calculateStillFrame({durationInFrames: 300, stillFrame: 900}), 299);
  assert.equal(calculateStillFrame({durationInFrames: 1, stillFrame: -5}), 0);
});

test('a scene plays only when the reader has not paused it, it is on screen and the tab is visible', () => {
  for (const isPausedByReader of [false, true]) {
    for (const isOnscreen of [false, true]) {
      for (const isPageVisible of [false, true]) {
        assert.equal(
          isScenePlaying({isPausedByReader, isOnscreen, isPageVisible}),
          !isPausedByReader && isOnscreen && isPageVisible,
        );
      }
    }
  }
});

test('the reader choice wins; before it, reduced motion and an unknown preference start paused', () => {
  assert.equal(isPausedForReader({readerChoice: null, isReducedMotion: null}), true);
  assert.equal(isPausedForReader({readerChoice: null, isReducedMotion: true}), true);
  assert.equal(isPausedForReader({readerChoice: null, isReducedMotion: false}), false);
  assert.equal(isPausedForReader({readerChoice: false, isReducedMotion: true}), false);
  assert.equal(isPausedForReader({readerChoice: true, isReducedMotion: false}), true);
});
