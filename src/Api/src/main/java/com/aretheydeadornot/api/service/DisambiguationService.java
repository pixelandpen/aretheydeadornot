package com.aretheydeadornot.api.service;

import com.aretheydeadornot.api.model.DidYouMeanCandidate;
import com.aretheydeadornot.api.model.PersonRecord;
import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import org.springframework.stereotype.Service;

@Service
public class DisambiguationService {
    public record Options(
            double relativeSitelinkThreshold,
            int closeSitelinkGap,
            int maxAlternatives
    ) {
        public static Options defaults() {
            return new Options(0.20, 10, 2);
        }
    }

    public record Result(
            PersonRecord primary,
            List<DidYouMeanCandidate> didYouMean
    ) {}

    private final Options options;

    public DisambiguationService() {
        this(Options.defaults());
    }

    public DisambiguationService(Options options) {
        this.options = options == null ? Options.defaults() : options;
    }

    public Result selectBestMatch(List<PersonRecord> candidates) {
        if (candidates == null || candidates.isEmpty()) {
            return new Result(null, List.of());
        }

        List<PersonRecord> ordered = new ArrayList<>(candidates);
        ordered.sort(Comparator.comparingInt(PersonRecord::sitelinks).reversed()
                .thenComparing(PersonRecord::qid));

        PersonRecord primary = ordered.getFirst();
        List<DidYouMeanCandidate> alternatives = new ArrayList<>(options.maxAlternatives());

        for (int i = 1; i < ordered.size() && alternatives.size() < options.maxAlternatives(); i++) {
            PersonRecord candidate = ordered.get(i);
            if (isCloseCandidate(primary.sitelinks(), candidate.sitelinks())) {
                alternatives.add(new DidYouMeanCandidate(
                        candidate.qid(),
                        candidate.name(),
                        candidate.isDead(),
                        candidate.birthDate(),
                        candidate.deathDate(),
                        candidate.sitelinks(),
                        candidate.occupations()
                ));
            }
        }

        return new Result(primary, List.copyOf(alternatives));
    }

    private boolean isCloseCandidate(int topSitelinks, int candidateSitelinks) {
        if (topSitelinks <= 0) {
            return true;
        }
        if (topSitelinks - candidateSitelinks <= options.closeSitelinkGap()) {
            return true;
        }
        double ratio = (double) candidateSitelinks / topSitelinks;
        return ratio >= options.relativeSitelinkThreshold();
    }
}
